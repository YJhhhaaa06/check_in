package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "ck_session"
	guestCookieName   = "ck_uid"
	sessionTTL        = 30 * 24 * time.Hour
	passwordMinBytes  = 8
	passwordMaxBytes  = 72 // bcrypt 的上限
)

var (
	// 只要求「长得像邮箱」，不校验真实可达；账号仅在本应用内使用。
	accountPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	loginLimiter   = newAttemptLimiter(10)
	cookieSecure   = envOr("COOKIE_SECURE", "") == "1"
)

type ctxKey struct{}

var userKey ctxKey

type authUser struct {
	ID            int64
	Account       string
	Name          string
	Authenticated bool
}

func (u authUser) view() map[string]any {
	return map[string]any{
		"authenticated": u.Authenticated,
		"account":       u.Account,
		"name":          u.Name,
	}
}

// ---------- 中间件 ----------

// withUser 优先使用登录会话，没有会话时回退到游客 cookie。
func withUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := sessionUser(r); ok {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
			return
		}
		if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
			clearCookie(w, sessionCookieName)
		}
		id, err := ensureGuestUser(w, r)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "身份初始化失败")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, authUser{ID: id})))
	})
}

func requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := sessionUser(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "请先登录")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

func currentAuth(r *http.Request) authUser {
	u, _ := r.Context().Value(userKey).(authUser)
	return u
}

func currentUser(r *http.Request) int64 {
	return currentAuth(r).ID
}

// ---------- 会话 ----------

func sessionUser(r *http.Request) (authUser, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return authUser{}, false
	}

	var u authUser
	var account sql.NullString
	err = db.QueryRow(
		`SELECT u.id, u.account, u.name
		   FROM sessions s JOIN users u ON u.id = s.user_id
		  WHERE s.token_hash = ? AND s.expires_at > UTC_TIMESTAMP()`,
		hashToken(c.Value),
	).Scan(&u.ID, &account, &u.Name)
	if err != nil {
		return authUser{}, false
	}
	u.Account = account.String
	u.Authenticated = account.Valid
	return u, true
}

func createSession(w http.ResponseWriter, userID int64) error {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := time.Now().UTC().Add(sessionTTL)
	// 用 UTC 字符串写入，避免驱动按 loc=Local 转换后与 UTC_TIMESTAMP() 差 8 小时。
	if _, err := db.Exec(
		"INSERT INTO sessions (user_id, token_hash, expires_at) VALUES (?, ?, ?)",
		userID, hashToken(token), expires.Format("2006-01-02 15:04:05"),
	); err != nil {
		return err
	}
	setCookie(w, sessionCookieName, token, sessionTTL)
	return nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func setCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure,
		MaxAge:   int(ttl.Seconds()),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure,
		MaxAge:   -1,
		SameSite: http.SameSiteLaxMode,
	})
}

// ---------- 游客身份 ----------

// ensureGuestUser 只认还没绑定账号的行；已注册用户即使 owner_key 泄露也不能当游客登录。
func ensureGuestUser(w http.ResponseWriter, r *http.Request) (int64, error) {
	if c, err := r.Cookie(guestCookieName); err == nil && c.Value != "" {
		var id int64
		err := db.QueryRow(
			"SELECT id FROM users WHERE owner_key = ? AND account IS NULL", c.Value,
		).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}

	key := newUUID()
	res, err := db.Exec("INSERT INTO users (owner_key) VALUES (?)", key)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	setCookie(w, guestCookieName, key, 365*24*time.Hour)
	return id, nil
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ---------- 账号与密码校验 ----------

func normalizeAccount(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) == 0 || len(s) > 128 || !accountPattern.MatchString(s) {
		return "", errors.New("账号格式应为邮箱形式，例如 you@example.com")
	}
	return s, nil
}

func validatePassword(p string) error {
	n := len([]byte(p))
	if n < passwordMinBytes {
		return errors.New("密码至少 8 位")
	}
	if n > passwordMaxBytes {
		return errors.New("密码不能超过 72 字节")
	}
	return nil
}

func defaultName(account string) string {
	if i := strings.IndexByte(account, '@'); i > 0 {
		return account[:i]
	}
	return account
}

// ---------- 登录限流 ----------

type attemptLimiter struct {
	mu     sync.Mutex
	window time.Time
	counts map[string]int
	limit  int
}

func newAttemptLimiter(limit int) *attemptLimiter {
	return &attemptLimiter{counts: make(map[string]int), limit: limit}
}

func (l *attemptLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.window) > 5*time.Minute {
		l.window = now
		l.counts = make(map[string]int)
	}
	if l.counts[key] >= l.limit {
		return false
	}
	l.counts[key]++
	return true
}

func (l *attemptLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.counts, key)
}

// ---------- 接口 ----------

type authRequest struct {
	Account  string `json:"account"`
	Password string `json:"password"`
}

func handleRegister(w http.ResponseWriter, r *http.Request) {
	var req authRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	account, err := normalizeAccount(req.Account)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validatePassword(req.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "注册失败")
		return
	}

	var existing int64
	err = db.QueryRow("SELECT id FROM users WHERE account = ?", account).Scan(&existing)
	if err == nil {
		writeError(w, http.StatusConflict, "该账号已被使用")
		return
	}
	if err != sql.ErrNoRows {
		writeError(w, http.StatusInternalServerError, "注册失败")
		return
	}

	var userID int64
	if c, err := r.Cookie(guestCookieName); err == nil && c.Value != "" {
		var id int64
		err := db.QueryRow(
			"SELECT id FROM users WHERE owner_key = ? AND account IS NULL", c.Value,
		).Scan(&id)
		if err == nil {
			userID = id
		} else if err != sql.ErrNoRows {
			writeError(w, http.StatusInternalServerError, "注册失败")
			return
		}
	}

	name := defaultName(account)
	if userID > 0 {
		_, err = db.Exec(
			"UPDATE users SET account = ?, password_hash = ?, name = ? WHERE id = ?",
			account, string(hash), name, userID,
		)
	} else {
		var res sql.Result
		res, err = db.Exec(
			"INSERT INTO users (owner_key, account, password_hash, name) VALUES (?, ?, ?, ?)",
			newUUID(), account, string(hash), name,
		)
		if err == nil {
			userID, err = res.LastInsertId()
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "Duplicate entry") {
			writeError(w, http.StatusConflict, "该账号已被使用")
			return
		}
		writeError(w, http.StatusInternalServerError, "注册失败")
		return
	}

	if err := createSession(w, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "注册失败")
		return
	}
	// 游客行已绑定账号，旧 guest cookie 不能继续作为身份使用。
	clearCookie(w, guestCookieName)

	u, err := loadAuthUser(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "注册失败")
		return
	}
	writeJSON(w, http.StatusCreated, u.view())
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	var req authRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	account, err := normalizeAccount(req.Account)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !loginLimiter.allow(account) {
		writeError(w, http.StatusTooManyRequests, "尝试次数过多，请 5 分钟后再试")
		return
	}

	var userID int64
	var hash string
	err = db.QueryRow(
		"SELECT id, password_hash FROM users WHERE account = ?", account,
	).Scan(&userID, &hash)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusUnauthorized, "账号或密码错误")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "登录失败")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "账号或密码错误")
		return
	}

	loginLimiter.reset(account)
	_, _ = db.Exec("DELETE FROM sessions WHERE expires_at < UTC_TIMESTAMP()")
	if err := createSession(w, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "登录失败")
		return
	}

	u, err := loadAuthUser(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "登录失败")
		return
	}
	writeJSON(w, http.StatusOK, u.view())
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_, _ = db.Exec("DELETE FROM sessions WHERE token_hash = ?", hashToken(c.Value))
	}
	clearCookie(w, sessionCookieName)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleMe 只读会话，不创建游客，避免首屏并发请求各建一个游客。
func handleMe(w http.ResponseWriter, r *http.Request) {
	if u, ok := sessionUser(r); ok {
		writeJSON(w, http.StatusOK, u.view())
		return
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		clearCookie(w, sessionCookieName)
	}
	writeJSON(w, http.StatusOK, authUser{}.view())
}

func handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := currentAuth(r)
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := validatePassword(req.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var hash string
	if err := db.QueryRow("SELECT password_hash FROM users WHERE id = ?", u.ID).Scan(&hash); err != nil {
		writeError(w, http.StatusInternalServerError, "修改密码失败")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.CurrentPassword)) != nil {
		writeError(w, http.StatusBadRequest, "当前密码错误")
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "修改密码失败")
		return
	}
	if _, err := db.Exec("UPDATE users SET password_hash = ? WHERE id = ?", string(newHash), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "修改密码失败")
		return
	}

	// 其他设备立即失效，当前设备换一个新会话。
	_, _ = db.Exec("DELETE FROM sessions WHERE user_id = ?", u.ID)
	if err := createSession(w, u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "修改密码失败")
		return
	}
	writeJSON(w, http.StatusOK, u.view())
}

func loadAuthUser(id int64) (authUser, error) {
	var u authUser
	var account sql.NullString
	if err := db.QueryRow(
		"SELECT id, account, name FROM users WHERE id = ?", id,
	).Scan(&u.ID, &account, &u.Name); err != nil {
		return authUser{}, err
	}
	u.Account = account.String
	u.Authenticated = account.Valid
	return u, nil
}
