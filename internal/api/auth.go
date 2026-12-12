package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"hellopanel/internal/auth"
	"hellopanel/internal/store"
	"hellopanel/internal/util"
)

const (
	sessionCookie = "hp_sid"
	csrfCookie    = "hp_csrf"
)

type ctxKey struct{}

type authCtx struct {
	session store.Session
	user    store.User
}

func (s *Server) authed(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, user, err := s.sessionFrom(r)
		if err != nil {
			// 未初始化的面板引导前端进入「创建管理员」流程
			if s.needsSetup() {
				fail(w, http.StatusUnauthorized, CodeNeedSetup, "面板还没有创建管理员账号")
				return
			}
			fail(w, http.StatusUnauthorized, CodeUnauthorized, "登录已失效，请重新登录")
			return
		}
		if user.MustChange && !pathAllowedBeforePasswordChange(r.URL.Path) {
			fail(w, http.StatusForbidden, CodeNeedPassword, "请先修改初始密码")
			return
		}
		if isWriteMethod(r.Method) {
			if err := checkCSRF(r, sess.CSRF); err != nil {
				fail(w, http.StatusForbidden, CodeForbidden, err.Error())
				return
			}
			if !sameOrigin(r) {
				fail(w, http.StatusForbidden, CodeForbidden, "请求来源校验失败，请通过面板域名访问")
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, authCtx{session: sess, user: user})
		next(w, r.WithContext(ctx))
	})
}

func pathAllowedBeforePasswordChange(p string) bool {
	switch p {
	case "/api/auth/me", "/api/auth/change-password", "/api/auth/logout", "/api/meta":
		return true
	}
	return false
}

func isWriteMethod(m string) bool {
	switch m {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func (s *Server) sessionFrom(r *http.Request) (store.Session, store.User, error) {
	var zero store.Session
	c, err := r.Cookie(sessionCookie)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return zero, store.User{}, errors.New("no session")
	}
	hash := auth.HashToken(c.Value)
	var sess store.Session
	var user store.User
	found := false
	_ = s.Store.View(func(st *store.State) error {
		for i := range st.Sessions {
			if subtle.ConstantTimeCompare([]byte(st.Sessions[i].TokenHash), []byte(hash)) == 1 {
				now := time.Now()
				if now.After(st.Sessions[i].ExpiresAt) {
					return nil
				}
				if s.Cfg.IdleMinutes > 0 && !st.Sessions[i].LastSeen.IsZero() &&
					now.Sub(st.Sessions[i].LastSeen) > time.Duration(s.Cfg.IdleMinutes)*time.Minute {
					return nil
				}
				sess = st.Sessions[i]
				u := store.FindUserByID(st, sess.UserID)
				if u == nil {
					return nil
				}
				user = *u
				found = true
				return nil
			}
		}
		return nil
	})
	if !found {
		return zero, store.User{}, errors.New("invalid session")
	}
	if time.Since(sess.LastSeen) > time.Minute {
		sess.LastSeen = time.Now()
		_ = s.Store.Update(func(st *store.State) error {
			for i := range st.Sessions {
				if subtle.ConstantTimeCompare([]byte(st.Sessions[i].TokenHash), []byte(hash)) == 1 {
					st.Sessions[i].LastSeen = sess.LastSeen
					break
				}
			}
			return nil
		})
	}
	return sess, user, nil
}

func checkCSRF(r *http.Request, want string) error {
	if want == "" {
		return errors.New("会话缺少 CSRF 令牌，请重新登录")
	}
	got := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
	if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return errors.New("CSRF 校验失败，请刷新页面后重试")
	}
	return nil
}

// sameOrigin 校验 Origin / Referer，防止跨站请求伪造。
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		ref := r.Header.Get("Referer")
		if ref == "" {
			return true // 非浏览器客户端（curl / 脚本），CSRF Token 已足够
		}
		u, err := url.Parse(ref)
		if err != nil {
			return false
		}
		return strings.EqualFold(u.Host, r.Host)
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) current(r *http.Request) authCtx {
	v, _ := r.Context().Value(ctxKey{}).(authCtx)
	return v
}

// ---------- Cookie ----------

func (s *Server) setSessionCookies(w http.ResponseWriter, token, csrf string) {
	maxAge := s.Cfg.SessionHours * 3600
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookie,
		Value:    csrf,
		Path:     "/",
		HttpOnly: false, // 前端需要读取后放进请求头
		Secure:   s.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func (s *Server) clearSessionCookies(w http.ResponseWriter) {
	for _, name := range []string{sessionCookie, csrfCookie} {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: "", Path: "/", MaxAge: -1,
			HttpOnly: name == sessionCookie, Secure: s.Secure, SameSite: http.SameSiteLaxMode,
		})
	}
}

func (s *Server) newSessionLocked(st *store.State, user *store.User, ip, ua string) (store.Session, string, error) {
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return store.Session{}, "", err
	}
	csrf, err := util.RandomToken(24)
	if err != nil {
		return store.Session{}, "", err
	}
	now := time.Now()
	sess := store.Session{
		TokenHash: hash,
		UserID:    user.ID,
		CSRF:      csrf,
		IP:        ip,
		UA:        ua,
		CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(s.Cfg.SessionHours) * time.Hour),
		LastSeen:  now,
	}
	// 清理过期会话，并限制单用户会话数量，避免 state.json 无限增长
	kept := st.Sessions[:0]
	count := 0
	for _, old := range st.Sessions {
		if now.After(old.ExpiresAt) {
			continue
		}
		if old.UserID == user.ID {
			count++
			if count >= 20 {
				continue
			}
		}
		kept = append(kept, old)
	}
	st.Sessions = append(kept, sess)
	return sess, token, nil
}

// ---------- 登录 / 初始化 / 登出 ----------

type loginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

type userView struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	MustChange   bool   `json:"must_change_pwd"`
	TwoFA        bool   `json:"twofa"`
	RecoveryLeft int    `json:"recovery_left,omitempty"`
	LastLogin    string `json:"last_login,omitempty"`
	LastIP       string `json:"last_login_ip,omitempty"`
}

func toUserView(u *store.User) userView {
	v := userView{ID: u.ID, Username: u.Username, Role: u.Role, MustChange: u.MustChange, TwoFA: u.TOTPEnabled, RecoveryLeft: len(u.Recovery), LastIP: u.LastLoginIP}
	if u.LastLoginAt != nil {
		v.LastLogin = u.LastLoginAt.Format(time.RFC3339)
	}
	return v
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, CodeForbidden, "请求来源异常，请直接访问面板地址")
		return
	}
	if s.needsSetup() {
		fail(w, http.StatusConflict, CodeNeedSetup, "面板还没有初始化，请先创建管理员账号")
		return
	}
	var req loginReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	ip := s.clientIP(r)

	if allowed, wait := s.Limiter.Allowed(ip); !allowed {
		mins := int(wait.Minutes()) + 1
		fail(w, http.StatusTooManyRequests, CodeTooMany,
			"登录失败次数过多，请在 "+itoa(mins)+" 分钟后再试")
		return
	}

	var user store.User
	var found bool
	_ = s.Store.View(func(st *store.State) error {
		if u := store.FindUser(st, req.Username); u != nil {
			user = *u
			found = true
		}
		return nil
	})

	okPass := found && auth.VerifyPassword(user.PwdHash, req.Password)
	if !okPass {
		locked, _ := s.Limiter.Fail(ip)
		s.Audit.Log(store.AuditEntry{
			Time: time.Now(), User: req.Username, Action: "login", Target: ip,
			IP: ip, OK: false, Msg: "账号或密码不正确",
		})
		s.Sec.RecordFailedLogin(req.Username, ip, locked)
		if locked {
			fail(w, http.StatusTooManyRequests, CodeTooMany, "密码连续错误 5 次，已锁定 10 分钟")
			return
		}
		// 不区分「用户不存在」和「密码错误」，避免被用来探测账号
		fail(w, http.StatusUnauthorized, CodeUnauthorized, "账号或密码不正确")
		return
	}

	var totpStep int64
	var usedRecovery = -1
	if user.TOTPEnabled {
		code := strings.TrimSpace(req.Code)
		if code == "" {
			failData(w, http.StatusUnauthorized, CodeUnauthorized, "请输入两步验证码", map[string]any{"twofa_required": true})
			return
		}
		if step, ok := auth.VerifyTOTP(user.TOTPSecret, code, time.Now()); ok && step > user.TOTPLastStep {
			totpStep = step
		} else {
			want := auth.HashRecovery(code)
			for i, h := range user.Recovery {
				if subtle.ConstantTimeCompare([]byte(strings.ToLower(h)), []byte(strings.ToLower(want))) == 1 {
					usedRecovery = i
					break
				}
			}
			if usedRecovery < 0 {
				locked, _ := s.Limiter.Fail(ip)
				s.Audit.Log(store.AuditEntry{
					Time: time.Now(), User: req.Username, Action: "login_2fa", Target: ip,
					IP: ip, OK: false, Msg: "两步验证码不正确",
				})
				s.Sec.RecordFailedLogin(req.Username, ip, locked)
				if locked {
					fail(w, http.StatusTooManyRequests, CodeTooMany, "验证失败次数过多，已锁定 10 分钟")
					return
				}
				fail(w, http.StatusUnauthorized, CodeUnauthorized, "两步验证码不正确")
				return
			}
		}
	}

	s.Limiter.Reset(ip)
	var (
		sess  store.Session
		token string
	)
	err := s.Store.Update(func(st *store.State) error {
		u := store.FindUserByID(st, user.ID)
		if u == nil {
			return errors.New("账号不存在")
		}
		if totpStep > 0 {
			u.TOTPLastStep = totpStep
		}
		if usedRecovery >= 0 && usedRecovery < len(u.Recovery) {
			u.Recovery = append(u.Recovery[:usedRecovery], u.Recovery[usedRecovery+1:]...)
		}
		now := time.Now()
		u.LastLoginAt = &now
		u.LastLoginIP = ip
		u.FailedCount = 0
		var err error
		sess, token, err = s.newSessionLocked(st, u, ip, r.UserAgent())
		return err
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "登录失败："+err.Error())
		return
	}
	s.setSessionCookies(w, token, sess.CSRF)
	s.Audit.Log(store.AuditEntry{
		Time: time.Now(), User: user.Username, Action: "login", Target: ip, IP: ip, OK: true,
	})
	s.Sec.RecordLogin(user.Username, ip, r.UserAgent(), user.LastLoginIP)
	okMsg(w, "登录成功", map[string]any{
		"user":            toUserView(&user),
		"must_change_pwd": user.MustChange,
		"csrf":            sess.CSRF,
	})
}

type setupReq struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	PanelName string `json:"panel_name"`
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{2,31}$`)

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !s.needsSetup() {
		fail(w, http.StatusConflict, CodeConflict, "面板已经初始化过了")
		return
	}
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, CodeForbidden, "请求来源异常")
		return
	}
	var req setupReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !usernameRe.MatchString(req.Username) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "用户名需以字母开头，3-32 位，只能包含字母、数字、下划线")
		return
	}
	if err := auth.ValidatePassword(req.Password, req.Username); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "密码处理失败")
		return
	}
	id, _ := util.RandomToken(9)
	ip := s.clientIP(r)
	var sess store.Session
	var token string
	err = s.Store.Update(func(st *store.State) error {
		if len(st.Users) > 0 {
			return errors.New("面板已经初始化过了")
		}
		u := store.User{
			ID: id, Username: req.Username, PwdHash: hash, Role: "admin",
			CreatedAt: time.Now(), LastLoginIP: ip,
		}
		now := time.Now()
		u.LastLoginAt = &now
		st.Users = append(st.Users, u)
		var err error
		sess, token, err = s.newSessionLocked(st, &u, ip, r.UserAgent())
		return err
	})
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	s.setSessionCookies(w, token, sess.CSRF)
	s.Audit.Log(store.AuditEntry{Time: time.Now(), User: req.Username, Action: "setup", OK: true, IP: ip})
	okMsg(w, "管理员账号创建成功", map[string]any{"csrf": sess.CSRF, "user": map[string]any{"username": req.Username}})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	ok(w, map[string]any{
		"user":       toUserView(&cur.user),
		"csrf":       cur.session.CSRF,
		"session_ip": cur.session.IP,
		"expires_at": cur.session.ExpiresAt.Format(time.RFC3339),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	_ = s.Store.Update(func(st *store.State) error {
		kept := st.Sessions[:0]
		for _, sess := range st.Sessions {
			if sess.TokenHash != cur.session.TokenHash {
				kept = append(kept, sess)
			}
		}
		st.Sessions = kept
		return nil
	})
	s.clearSessionCookies(w)
	s.Audit.Log(store.AuditEntry{Time: time.Now(), User: cur.user.Username, Action: "logout", OK: true, IP: s.clientIP(r)})
	ok(w, nil)
}

type changePwdReq struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	var req changePwdReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if !auth.VerifyPassword(cur.user.PwdHash, req.OldPassword) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "当前密码不正确")
		return
	}
	if req.NewPassword == req.OldPassword {
		fail(w, http.StatusBadRequest, CodeBadRequest, "新密码不能和旧密码相同")
		return
	}
	if err := auth.ValidatePassword(req.NewPassword, cur.user.Username); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "密码处理失败")
		return
	}
	var sess store.Session
	var token string
	err = s.Store.Update(func(st *store.State) error {
		u := store.FindUserByID(st, cur.user.ID)
		if u == nil {
			return errors.New("账号不存在")
		}
		u.PwdHash = hash
		u.MustChange = false
		// 改密后让其他设备上的会话立即失效
		kept := st.Sessions[:0]
		for _, old := range st.Sessions {
			if old.UserID == u.ID {
				continue
			}
			kept = append(kept, old)
		}
		st.Sessions = kept
		var err error
		sess, token, err = s.newSessionLocked(st, u, s.clientIP(r), r.UserAgent())
		return err
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, err.Error())
		return
	}
	s.setSessionCookies(w, token, sess.CSRF)
	s.Audit.Log(store.AuditEntry{Time: time.Now(), User: cur.user.Username, Action: "change_password", OK: true, IP: s.clientIP(r)})
	okMsg(w, "密码已更新", map[string]any{"csrf": sess.CSRF})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	items := []map[string]any{}
	_ = s.Store.View(func(st *store.State) error {
		for _, sess := range st.Sessions {
			if sess.UserID != cur.user.ID {
				continue
			}
			id := sess.TokenHash
			if len(id) > 12 {
				id = id[:12]
			}
			items = append(items, map[string]any{
				"id":         id,
				"ip":         sess.IP,
				"ua":         sess.UA,
				"last_seen":  sess.LastSeen.Format(time.RFC3339),
				"expires_at": sess.ExpiresAt.Format(time.RFC3339),
				"current":    sess.TokenHash == cur.session.TokenHash,
			})
		}
		return nil
	})
	ok(w, map[string]any{"sessions": items, "idle_minutes": s.Cfg.IdleMinutes})
}

func (s *Server) handleSessionRevoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	cur := s.current(r)
	removed := false
	self := false
	_ = s.Store.Update(func(st *store.State) error {
		kept := st.Sessions[:0]
		for _, sess := range st.Sessions {
			match := len(req.ID) >= 8 && strings.HasPrefix(sess.TokenHash, req.ID)
			if match {
				removed = true
				if sess.TokenHash == cur.session.TokenHash {
					self = true
				}
				continue
			}
			kept = append(kept, sess)
		}
		st.Sessions = kept
		return nil
	})
	if !removed {
		fail(w, http.StatusNotFound, CodeNotFound, "会话不存在")
		return
	}
	if self {
		s.clearSessionCookies(w)
	}
	s.auditWrite(cur.user.Username, "session_revoke", req.ID, r, nil)
	okMsg(w, "会话已下线", map[string]any{"self": self})
}

func (s *Server) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	if cur.user.TOTPEnabled {
		fail(w, http.StatusConflict, CodeConflict, "两步验证已经启用")
		return
	}
	secret, err := auth.NewTOTPSecret()
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "生成密钥失败")
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		if u := store.FindUserByID(st, cur.user.ID); u != nil {
			u.TOTPSecret = secret
			u.TOTPEnabled = false
			u.Recovery = nil
			u.TOTPLastStep = 0
		}
		return nil
	})
	ok(w, map[string]any{
		"secret": secret,
		"uri":    auth.TOTPURI(secret, cur.user.Username, "Hello Panel"),
	})
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	var secret string
	_ = s.Store.View(func(st *store.State) error {
		if u := store.FindUserByID(st, cur.user.ID); u != nil {
			secret = u.TOTPSecret
		}
		return nil
	})
	if secret == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请先生成两步验证密钥")
		return
	}
	step, okCode := auth.VerifyTOTP(secret, req.Code, time.Now())
	if !okCode {
		fail(w, http.StatusBadRequest, CodeBadRequest, "验证码不正确")
		return
	}
	codes, err := auth.NewRecoveryCodes(8)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "生成恢复码失败")
		return
	}
	hashes := make([]string, 0, len(codes))
	for _, c := range codes {
		hashes = append(hashes, auth.HashRecovery(c))
	}
	_ = s.Store.Update(func(st *store.State) error {
		if u := store.FindUserByID(st, cur.user.ID); u != nil {
			u.TOTPEnabled = true
			u.TOTPLastStep = step
			u.Recovery = hashes
			kept := st.Sessions[:0]
			for _, sess := range st.Sessions {
				if sess.UserID == u.ID && sess.TokenHash != cur.session.TokenHash {
					continue
				}
				kept = append(kept, sess)
			}
			st.Sessions = kept
		}
		return nil
	})
	s.auditWrite(cur.user.Username, "2fa_enable", cur.user.Username, r, nil)
	okMsg(w, "两步验证已启用", map[string]any{"recovery_codes": codes})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if !auth.VerifyPassword(cur.user.PwdHash, req.Password) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "密码不正确")
		return
	}
	valid := false
	if _, ok := auth.VerifyTOTP(cur.user.TOTPSecret, req.Code, time.Now()); ok {
		valid = true
	} else {
		want := auth.HashRecovery(req.Code)
		for _, h := range cur.user.Recovery {
			if subtle.ConstantTimeCompare([]byte(strings.ToLower(h)), []byte(strings.ToLower(want))) == 1 {
				valid = true
				break
			}
		}
	}
	if !valid {
		fail(w, http.StatusBadRequest, CodeBadRequest, "验证码不正确")
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		if u := store.FindUserByID(st, cur.user.ID); u != nil {
			u.TOTPEnabled = false
			u.TOTPSecret = ""
			u.TOTPLastStep = 0
			u.Recovery = nil
			kept := st.Sessions[:0]
			for _, sess := range st.Sessions {
				if sess.UserID == u.ID && sess.TokenHash != cur.session.TokenHash {
					continue
				}
				kept = append(kept, sess)
			}
			st.Sessions = kept
		}
		return nil
	})
	s.auditWrite(cur.user.Username, "2fa_disable", cur.user.Username, r, nil)
	okMsg(w, "两步验证已关闭", nil)
}

func (s *Server) handleTOTPRecovery(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	if !cur.user.TOTPEnabled {
		fail(w, http.StatusConflict, CodeConflict, "两步验证未启用")
		return
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if !auth.VerifyPassword(cur.user.PwdHash, req.Password) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "密码不正确")
		return
	}
	valid := false
	if _, ok := auth.VerifyTOTP(cur.user.TOTPSecret, req.Code, time.Now()); ok {
		valid = true
	} else {
		want := auth.HashRecovery(req.Code)
		for _, h := range cur.user.Recovery {
			if subtle.ConstantTimeCompare([]byte(strings.ToLower(h)), []byte(strings.ToLower(want))) == 1 {
				valid = true
				break
			}
		}
	}
	if !valid {
		fail(w, http.StatusBadRequest, CodeBadRequest, "验证码不正确")
		return
	}
	codes, err := auth.NewRecoveryCodes(8)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "生成恢复码失败")
		return
	}
	hashes := make([]string, 0, len(codes))
	for _, c := range codes {
		hashes = append(hashes, auth.HashRecovery(c))
	}
	_ = s.Store.Update(func(st *store.State) error {
		if u := store.FindUserByID(st, cur.user.ID); u != nil {
			u.Recovery = hashes
		}
		return nil
	})
	s.auditWrite(cur.user.Username, "2fa_recovery_regenerate", cur.user.Username, r, nil)
	okMsg(w, "恢复码已重新生成", map[string]any{"recovery_codes": codes, "recovery_left": len(codes)})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
