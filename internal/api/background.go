package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"hellopanel/internal/sslcert"
	"hellopanel/internal/store"
)

// ---------- 证书自动续签 ----------

// certJanitor 每 6 小时巡检一次证书：剩余 < 30 天自动续签，连续失败会在页面提示。
func (s *Server) certJanitor(ctx context.Context) {
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.renewDueCerts()
			s.cleanupSessions()
			timer.Reset(6 * time.Hour)
		}
	}
}

func (s *Server) renewDueCerts() {
	type job struct {
		domain  string
		domains []string
	}
	var jobs []job
	_ = s.Store.View(func(st *store.State) error {
		for _, c := range st.Certs {
			if !c.AutoRenew || c.Domain == "" {
				continue
			}
			if c.ExpireAt.IsZero() || time.Until(c.ExpireAt) > 30*24*time.Hour {
				continue
			}
			domains := append([]string(nil), c.Domains...)
			if len(domains) == 0 {
				domains = []string{c.Domain}
			}
			jobs = append(jobs, job{domain: c.Domain, domains: domains})
		}
		return nil
	})
	if len(jobs) == 0 {
		_ = s.Store.Update(func(st *store.State) error {
			st.Settings.LastCertCheck = time.Now()
			return nil
		})
		return
	}
	if ok, msg := s.SSL.Available(); !ok {
		log.Printf("[cert] 跳过自动续签：%s", msg)
		return
	}
	for _, j := range jobs {
		log.Printf("[cert] 开始自动续签 %s", j.domain)
		logText, expire, err := s.SSL.RenewDomains(j.domain, j.domains, false)
		_ = logText
		now := time.Now()
		_ = s.Store.Update(func(st *store.State) error {
			c := store.FindCert(st, j.domain)
			if c == nil {
				return nil
			}
			c.LastTryAt = &now
			if err != nil {
				c.FailCount++
				c.LastError = err.Error()
			} else {
				c.FailCount = 0
				c.LastError = ""
				c.ExpireAt = expire
			}
			st.Settings.LastCertCheck = now
			return nil
		})
		if err != nil {
			log.Printf("[cert] %s 自动续签失败：%v", j.domain, err)
			s.Audit.Log(store.AuditEntry{
				Time: now, User: "system", Action: "ssl_auto_renew", Target: j.domain,
				OK: false, Msg: err.Error(),
			})
			continue
		}
		log.Printf("[cert] %s 自动续签成功，新到期时间 %s", j.domain, expire.Format(time.RFC3339))
		s.Audit.Log(store.AuditEntry{
			Time: now, User: "system", Action: "ssl_auto_renew", Target: j.domain, OK: true,
		})
	}
}

func (s *Server) cleanupSessions() {
	now := time.Now()
	_ = s.Store.Update(func(st *store.State) error {
		kept := st.Sessions[:0]
		for _, sess := range st.Sessions {
			if now.Before(sess.ExpiresAt) {
				kept = append(kept, sess)
			}
		}
		st.Sessions = kept
		return nil
	})
}

// ---------- 平台心跳（可选，仅在配置了平台地址与激活 token 时启用） ----------

func (s *Server) startPlatformHeartbeat() {
	s.platformMu.Lock()
	defer s.platformMu.Unlock()
	if s.bgCtx == nil {
		return
	}
	if s.platformCancel != nil {
		s.platformCancel()
	}
	ctx, cancel := context.WithCancel(s.bgCtx)
	s.platformCancel = cancel
	s.platformRunning = true
	go s.platformLoop(ctx)
}

// stopPlatformHeartbeat 停止心跳协程（取消绑定 / 清空平台配置时使用）。
func (s *Server) stopPlatformHeartbeat() {
	s.platformMu.Lock()
	defer s.platformMu.Unlock()
	if s.platformCancel != nil {
		s.platformCancel()
		s.platformCancel = nil
	}
	s.platformRunning = false
}

func (s *Server) platformBound() bool {
	bound := false
	_ = s.Store.View(func(st *store.State) error {
		bound = st.Settings.PlatformBound
		return nil
	})
	return bound
}

func (s *Server) platformLoop(ctx context.Context) {
	// 先激活绑定，再进入心跳循环
	if err := s.platformActivate(ctx); err != nil {
		log.Printf("[platform] 激活失败（稍后重试）：%v", err)
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.platformBound() {
				if err := s.platformActivate(ctx); err != nil {
					log.Printf("[platform] 激活重试失败：%v", err)
					continue
				}
			}
			if err := s.platformHeartbeatOnce(ctx); err != nil {
				log.Printf("[platform] 心跳失败：%v", err)
			}
		}
	}
}

func (s *Server) platformActivate(ctx context.Context) error {
	bound := false
	_ = s.Store.View(func(st *store.State) error {
		bound = st.Settings.PlatformBound
		return nil
	})
	if bound {
		return nil
	}
	var resp struct {
		ServerID   string `json:"server_id"`
		AgentToken string `json:"agent_token"`
	}
	if err := s.platformCall(ctx, "/api/platform/activate", s.platformPayload(), &resp); err != nil {
		return err
	}
	if resp.AgentToken != "" {
		// 平台会下发长期心跳 token，替换一次性激活码，避免 24 小时后心跳失效。
		s.Cfg.Platform.Token = resp.AgentToken
		if err := s.Cfg.Save(s.CfgPath); err != nil {
			log.Printf("[platform] 保存心跳 token 失败（重启后需要重新激活）：%v", err)
		}
	}
	_ = s.Store.Update(func(st *store.State) error {
		st.Settings.PlatformBound = true
		st.Settings.PlatformID = resp.ServerID
		return nil
	})
	log.Printf("[platform] 已激活绑定，服务器 ID：%s", resp.ServerID)
	return nil
}

func (s *Server) platformHeartbeatOnce(ctx context.Context) error {
	var payload = s.platformPayload()
	return s.platformCall(ctx, "/api/platform/heartbeat", payload, nil)
}

func (s *Server) platformPayload() map[string]any {
	host, _ := os.Hostname()
	return map[string]any{
		"hostname":   host,
		"version":    s.Version,
		"os":         runtime.GOOS,
		"arch":       runtime.GOARCH,
		"ips":        sslcert.LocalIPs(),
		"listen":     s.Cfg.Listen,
		"uptime_sec": int64(time.Since(s.StartAt).Seconds()),
		"timestamp":  time.Now().Format(time.RFC3339),
	}
}

func (s *Server) platformCall(ctx context.Context, path string, payload any, out any) error {
	base := strings.TrimRight(s.Cfg.Platform.URL, "/")
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.Cfg.Platform.Token)
	client := &http.Client{Timeout: 20 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("平台返回 HTTP %d", res.StatusCode)
	}
	if out != nil {
		dec := json.NewDecoder(res.Body)
		if err := dec.Decode(out); err != nil {
			return err
		}
	}
	return nil
}

// ExportAudit 把审计日志备份到数据目录（供卸载前留档）。
func (s *Server) ExportAudit() error {
	src := filepath.Join(s.Cfg.DataDir, "audit.log")
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	dest := filepath.Join(s.Cfg.DataDir, "audit-backup-"+time.Now().Format("20060102-150405")+".log")
	return os.WriteFile(dest, data, 0o600)
}
