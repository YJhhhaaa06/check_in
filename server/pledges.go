package main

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
	dir := envOr("UPLOAD_DIR", "data/uploads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("创建承诺资料目录失败: %v", err)
	}
	return dir
}

func loadLatestPledge(contractID int64) (*pledgeRow, error) {
	var row pledgeRow
	var image sql.NullString
	err := db.QueryRow(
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
func handleSavePledge(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	rule, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if rule.Status != "active" {
		writeError(w, http.StatusConflict, "合约已结束，不能修改承诺资料")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxPledgeImageBytes+(1<<20))
	if err := r.ParseMultipartForm(maxPledgeImageBytes); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误或图片过大")
		return
	}
	text := strings.TrimSpace(r.FormValue("text"))
	if len([]rune(text)) > maxPledgeTextRunes {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("承诺内容不超过 %d 字", maxPledgeTextRunes))
		return
	}

	cur, err := loadLatestPledge(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取承诺资料失败")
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
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		imageName = saved
	} else if ferr != http.ErrMissingFile {
		writeError(w, http.StatusBadRequest, "读取图片失败")
		return
	}
	if r.FormValue("removeImage") == "true" {
		imageName = ""
	}
	if text == "" && imageName == "" {
		writeError(w, http.StatusBadRequest, "承诺资料不能为空")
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
	if _, err := db.Exec(
		"INSERT INTO contract_pledges (contract_id, version, text, image) VALUES (?, ?, ?, ?)",
		id, version, text, image,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "保存承诺资料失败")
		return
	}

	if cur != nil {
		notifyPledgeChanged(id, me, currentAuth(r).Account, cur)
	}
	writeContractView(w, me, id)
}

// notifyPledgeChanged 推送修改前的版本：新版本随时能看到，被覆盖的旧版本只有这里能看到。
func notifyPledgeChanged(contractID, actorID int64, actorAccount string, old *pledgeRow) {
	var title string
	var strict int
	if err := db.QueryRow(
		"SELECT title, strict FROM contracts WHERE id = ?", contractID,
	).Scan(&title, &strict); err != nil {
		log.Printf("读取合约失败: %v", err)
		return
	}
	if strict != 1 {
		return
	}

	body := fmt.Sprintf("%s 修改了合约「%s」的承诺资料", actorText(actorAccount), title)
	if old.Text != "" {
		body += "\n修改前：" + old.Text
	}
	pledgeVersion := 0
	if old.Image != "" {
		pledgeVersion = old.Version
		body += "\n修改前还附有一张图片。"
	}
	notifyContractSupervisors(contractID, actorID, "contract_pledge_changed", severityCritical, body, pledgeVersion)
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

// canViewContract 与合约可见性保持一致：所有者或已被分享的监督者。
func canViewContract(userID, contractID int64) bool {
	if owns, err := ownsContract(userID, contractID); err == nil && owns {
		return true
	}
	var n int
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM contract_shares WHERE contract_id = ? AND user_id = ?", contractID, userID,
	).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

func handlePledgeImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	if !canViewContract(currentUser(r), id) {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))
	servePledgeImage(w, r, id, version)
}

// handleNotificationPledgeImage 按通知收件人鉴权，供被移除的监督者查看通知里附带的资料。
func handleNotificationPledgeImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "通知 ID 无效")
		return
	}
	var contractID, version sql.NullInt64
	err = db.QueryRow(
		`SELECT contract_id, pledge_version FROM notifications
		  WHERE id = ? AND user_id = ?`, id, currentUser(r),
	).Scan(&contractID, &version)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取通知失败")
		return
	}
	if !contractID.Valid || !version.Valid {
		http.NotFound(w, r)
		return
	}
	servePledgeImage(w, r, contractID.Int64, int(version.Int64))
}

// handleSharedPledgeImage 供免登录监督页使用，token 与合约一一对应。
func handleSharedPledgeImage(w http.ResponseWriter, r *http.Request) {
	var contractID int64
	if err := db.QueryRow(
		"SELECT contract_id FROM supervisors WHERE token = ?", r.PathValue("token"),
	).Scan(&contractID); err != nil {
		http.NotFound(w, r)
		return
	}
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))
	servePledgeImage(w, r, contractID, version)
}

// servePledgeImage version 为 0 表示当前版本；图片只走鉴权路由，不进静态目录。
func servePledgeImage(w http.ResponseWriter, r *http.Request, contractID int64, version int) {
	query := `SELECT image FROM contract_pledges
	           WHERE contract_id = ? ORDER BY version DESC LIMIT 1`
	args := []any{contractID}
	if version > 0 {
		query = `SELECT image FROM contract_pledges WHERE contract_id = ? AND version = ?`
		args = append(args, version)
	}
	var image sql.NullString
	if err := db.QueryRow(query, args...).Scan(&image); err != nil {
		http.NotFound(w, r)
		return
	}
	if !image.Valid || image.String == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, filepath.Join(pledgeDir(), filepath.Base(image.String)))
}
