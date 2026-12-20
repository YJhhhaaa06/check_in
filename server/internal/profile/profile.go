package profile

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"checkin/internal/auth"
	"checkin/internal/platform"
)

// displayNameMaxRunes 是昵称与好友备注的长度上限（按 Unicode 码点计）。
const displayNameMaxRunes = 24

// displayNameExpr 计算当前查看者视角的用户展示名：备注 > 全局昵称 > 账号。
// 使用前提：users 别名固定为 u，并 LEFT JOIN friend_remarks fr ON fr.owner_id = 查看者 AND fr.target_id = u.id。
const DisplayNameExpr = "COALESCE(NULLIF(fr.remark, ''), NULLIF(u.name, ''), COALESCE(u.account, ''), '')"

// normalizeDisplayText 负责全局昵称与好友备注的统一校验：去首尾空白、非空、长度上限、禁止控制字符。
func NormalizeDisplayText(raw, label string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%s不能为空", label)
	}
	if utf8.RuneCountInString(s) > displayNameMaxRunes {
		return "", fmt.Errorf("%s最多 %d 个字符", label, displayNameMaxRunes)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%s不能包含控制字符", label)
		}
	}
	return s, nil
}

// handleUpdateMe 修改当前用户的全局昵称，账号保持不变。
func HandleUpdateMe(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentAuth(r)
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	name, err := NormalizeDisplayText(req.Name, "昵称")
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := platform.DB.Exec("UPDATE users SET name = ? WHERE id = ?", name, u.ID); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "修改昵称失败")
		return
	}
	u.Name = name
	platform.WriteJSON(w, http.StatusOK, u.View())
}
