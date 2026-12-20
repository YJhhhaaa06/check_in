package contract

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"checkin/internal/auth"
	"checkin/internal/notify"
	"checkin/internal/platform"
)

const (
	maxPledgeImageBytes = 5 << 20
	maxPledgeTextRunes  = 500
)

type pledgeView struct {
	Version   int    `json:"version"`
	Text      string `json:"text"`
	HasImage  bool   `json:"hasImage"`
	UpdatedAt string `json:"updatedAt"`
}

// pledgeRow 是内部读写的版本行，image 是磁盘上的文件名。
type pledgeRow struct {
	Version   int
	Text      string
	Image     string
	UpdatedAt time.Time
}

func pledgeDir() string {
	dir := platform.EnvOr("UPLOAD_DIR", "data/uploads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("创建承诺资料目录失败: %v", err)
	}
	return dir
}

func loadLatestPledge(contractID int64) (*pledgeRow, error) {
	var row pledgeRow
	var image sql.NullString
	err := platform.DB.QueryRow(
		`SELECT version, text, COALESCE(image, ''), created_at
		   FROM contract_pledges
		  WHERE contract_id = ?
		  ORDER BY version DESC
		  LIMIT 1`, contractID,
	).Scan(&row.Version, &row.Text, &image, &row.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row.Image = image.String
	return &row, nil
}

func pledgeViewOf(row *pledgeRow) *pledgeView {
	if row == nil {
		return nil
	}
	return &pledgeView{
		Version:   row.Version,
		Text:      row.Text,
		HasImage:  row.Image != "",
		UpdatedAt: row.UpdatedAt.Format("2006-01-02"),
	}
}

// latestPledgeImageVersion 只在当前版本带图时返回版本号，供危险事件消息附图。
func latestPledgeImageVersion(contractID int64) int {
	row, err := loadLatestPledge(contractID)
	if err != nil || row == nil || row.Image == "" {
		return 0
	}
	return row.Version
}

// handleSavePledge 追加一版承诺资料。首次填写不推送，之后的修改在严格模式下算 critical。
func HandleSavePledge(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	rule, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if rule.Status != "active" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能修改承诺资料")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxPledgeImageBytes+(1<<20))
	if err := r.ParseMultipartForm(maxPledgeImageBytes); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误或图片过大")
		return
	}
	text := strings.TrimSpace(r.FormValue("text"))
	if len([]rune(text)) > maxPledgeTextRunes {
		platform.WriteError(w, http.StatusBadRequest, fmt.Sprintf("承诺内容不超过 %d 字", maxPledgeTextRunes))
		return
	}

	cur, err := loadLatestPledge(id)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取承诺资料失败")
		return
	}
	imageName := ""
	if cur != nil {
		imageName = cur.Image
	}

	file, _, ferr := r.FormFile("image")
	if ferr == nil {
		defer file.Close()
		saved, err := savePledgeImage(file)
		if err != nil {
			platform.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		imageName = saved
	} else if ferr != http.ErrMissingFile {
		platform.WriteError(w, http.StatusBadRequest, "读取图片失败")
		return
	}
	if r.FormValue("removeImage") == "true" {
		imageName = ""
	}
	if text == "" && imageName == "" {
		platform.WriteError(w, http.StatusBadRequest, "承诺资料不能为空")
		return
	}

	version := 1
	if cur != nil {
		version = cur.Version + 1
	}
	var image any
	if imageName != "" {
		image = imageName
	}
	if _, err := platform.DB.Exec(
		"INSERT INTO contract_pledges (contract_id, version, text, image) VALUES (?, ?, ?, ?)",
		id, version, text, image,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "保存承诺资料失败")
		return
	}

	if cur != nil {
		notifyPledgeChanged(id, me, auth.CurrentAuth(r).Account, cur)
	}
	writeContractView(w, me, id)
}

// notifyPledgeChanged 推送修改前的版本快照；监督者只通过通知查看承诺资料。
func notifyPledgeChanged(contractID, actorID int64, actorAccount string, old *pledgeRow) {
	var title string
	var strict int
	if err := platform.DB.QueryRow(
		"SELECT title, strict FROM contracts WHERE id = ?", contractID,
	).Scan(&title, &strict); err != nil {
		log.Printf("读取合约失败: %v", err)
		return
	}
	if strict != 1 {
		return
	}

	body := fmt.Sprintf("%s 修改了合约「%s」的承诺资料", notify.ActorText(actorAccount), title)
	if old.Text != "" {
		body += "\n修改前：" + old.Text
	}
	pledgeVersion := 0
	if old.Image != "" {
		pledgeVersion = old.Version
		body += "\n修改前还附有一张图片。"
	}
	notify.NotifyContractSupervisors(contractID, actorID, "contract_pledge_changed", notify.SeverityCritical, body, pledgeVersion)
}

func savePledgeImage(file io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxPledgeImageBytes+1))
	if err != nil {
		return "", fmt.Errorf("读取图片失败")
	}
	if len(data) > maxPledgeImageBytes {
		return "", fmt.Errorf("图片不能超过 5MB")
	}
	ext := map[string]string{
		"image/jpeg": ".jpg",
		"image/png":  ".png",
		"image/webp": ".webp",
	}[http.DetectContentType(data)]
	if ext == "" {
		return "", fmt.Errorf("只支持 JPG / PNG / WebP")
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("生成文件名失败")
	}
	name := hex.EncodeToString(raw) + ext
	if err := os.WriteFile(filepath.Join(pledgeDir(), name), data, 0o644); err != nil {
		return "", fmt.Errorf("保存图片失败")
	}
	return name, nil
}

// handlePledgeImage 只允许合约所有者读取自己的当前或历史承诺图片；
// 监督者只能在通知页面按通知收件人鉴权查看附带的版本快照。
func HandlePledgeImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	owns, err := ownsContract(auth.CurrentUser(r), id)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if !owns {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))
	servePledgeImage(w, r, id, version)
}

// handleNotificationPledgeImage 按通知收件人鉴权，供被移除的监督者查看通知里附带的资料。
func HandleNotificationPledgeImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "通知 ID 无效")
		return
	}
	var contractID, version sql.NullInt64
	err = platform.DB.QueryRow(
		`SELECT contract_id, pledge_version FROM notifications
		  WHERE id = ? AND user_id = ?`, id, auth.CurrentUser(r),
	).Scan(&contractID, &version)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取通知失败")
		return
	}
	if !contractID.Valid || !version.Valid {
		http.NotFound(w, r)
		return
	}
	servePledgeImage(w, r, contractID.Int64, int(version.Int64))
}

// servePledgeImage version 为 0 表示当前版本；图片只走鉴权路由，不进静态目录。
// 指定版本的 URL 内容不会变化，可以缓存；不带版本号的视图不缓存，避免换图后读到旧图。
func servePledgeImage(w http.ResponseWriter, r *http.Request, contractID int64, version int) {
	query := `SELECT image FROM contract_pledges
	           WHERE contract_id = ? ORDER BY version DESC LIMIT 1`
	args := []any{contractID}
	if version > 0 {
		query = `SELECT image FROM contract_pledges WHERE contract_id = ? AND version = ?`
		args = append(args, version)
	}
	var image sql.NullString
	if err := platform.DB.QueryRow(query, args...).Scan(&image); err != nil {
		http.NotFound(w, r)
		return
	}
	if !image.Valid || image.String == "" {
		http.NotFound(w, r)
		return
	}
	if version > 0 {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	http.ServeFile(w, r, filepath.Join(pledgeDir(), filepath.Base(image.String)))
}
