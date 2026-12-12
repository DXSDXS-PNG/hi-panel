package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"hellopanel/internal/store"
)

type analyzeReq struct {
	ID string `json:"id"`
}

func (s *Server) handleSecurityAnalyze(w http.ResponseWriter, r *http.Request) {
	var req analyzeReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	ev, found := s.Sec.EventByID(req.ID)
	if !found {
		fail(w, http.StatusNotFound, CodeNotFound, "安全事件不存在")
		return
	}
	cfg := s.Cfg.AI
	if strings.TrimSpace(cfg.APIKey) == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请先在设置 → AI 助手配置 DeepSeek API Key")
		return
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.deepseek.com"
	}
	prompt := fmt.Sprintf("安全事件：类型=%s，级别=%s，标题=%s，详情=%s，站点=%s，路径=%s，账号=%s，IP=%s。",
		ev.Kind, ev.Severity, ev.Title, ev.Detail, ev.Site, ev.Path, ev.User, ev.IP)
	serverContext := ""
	if cfg.ServerIP != "" || cfg.ServerUser != "" {
		credential := "未配置"
		if cfg.ServerPassword != "" {
			credential = "已配置（不会发送密码内容）"
		}
		serverContext = fmt.Sprintf("\n服务器标识：IP=%s，SSH端口=%d，账号=%s，SSH密码=%s。",
			cfg.ServerIP, cfg.SSHPort, cfg.ServerUser, credential)
	}
	userPrompt := "请判断这条服务器安全事件是否更像外部入侵，而不是正常运维或面板操作。只返回 JSON：" +
		`{"intrusion":true或false,"severity":"提示|警告|高危","reason":"简短原因","recommendation":"处置建议"}` +
		"\n事件：" + prompt + serverContext
	body, _ := json.Marshal(map[string]any{
		"model": cfg.Model,
		"messages": []map[string]string{
			{"role": "system", "content": "你是服务器安全分析助手。只根据给定事件判断，不执行命令，不夸大结论。"},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0.1,
		"max_tokens":  500,
	})
	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "AI 接口地址不正确")
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		fail(w, http.StatusBadGateway, CodeCommand, "AI 分析失败："+err.Error())
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		fail(w, http.StatusBadGateway, CodeCommand, "AI 接口返回错误，请检查 Key、模型或接口地址")
		return
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &out) != nil || len(out.Choices) == 0 {
		fail(w, http.StatusBadGateway, CodeCommand, "AI 返回内容无法解析")
		return
	}
	content := strings.TrimSpace(out.Choices[0].Message.Content)
	var verdict struct {
		Intrusion      bool   `json:"intrusion"`
		Severity       string `json:"severity"`
		Reason         string `json:"reason"`
		Recommendation string `json:"recommendation"`
	}
	clean := strings.TrimSpace(strings.Trim(content, "`"))
	if i := strings.Index(clean, "{"); i >= 0 {
		if j := strings.LastIndex(clean, "}"); j > i {
			clean = clean[i : j+1]
		}
	}
	if json.Unmarshal([]byte(clean), &verdict) != nil {
		fail(w, http.StatusBadGateway, CodeCommand, "AI 返回内容不是有效 JSON")
		return
	}
	analysis := "未发现明显外部入侵"
	if verdict.Intrusion {
		analysis = "疑似外部入侵"
	}
	if verdict.Severity != "" {
		analysis += "（" + verdict.Severity + "）"
	}
	if verdict.Reason != "" {
		analysis += "\n原因：" + verdict.Reason
	}
	if verdict.Recommendation != "" {
		analysis += "\n建议：" + verdict.Recommendation
	}
	s.Sec.SetAnalysis(ev.ID, analysis, verdict.Intrusion)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "security_ai_analyze", ev.ID, r, nil)
	ok(w, map[string]any{"analysis": analysis, "intrusion": verdict.Intrusion})
}

type handleEventReq struct {
	ID     string `json:"id"`
	Repair bool   `json:"repair"`
}

func (s *Server) handleSecurityHandle(w http.ResponseWriter, r *http.Request) {
	var req handleEventReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	ev, ok := s.Sec.EventByID(req.ID)
	if !ok {
		fail(w, http.StatusNotFound, CodeNotFound, "安全事件不存在")
		return
	}
	action := "已标记为已处理"
	if req.Repair {
		switch ev.Kind {
		case "file":
			if ev.Path == "" {
				action = "事件没有可修复的文件路径"
			} else if _, err := s.Sec.Quarantine(ev.Path); err != nil {
				action = "修复失败：" + err.Error()
			} else {
				action = "文件已隔离"
			}
		case "login":
			cur := s.current(r)
			_ = s.Store.Update(func(st *store.State) error {
				kept := st.Sessions[:0]
				for _, sess := range st.Sessions {
					if sess.UserID == cur.user.ID && sess.TokenHash != cur.session.TokenHash {
						continue
					}
					kept = append(kept, sess)
				}
				st.Sessions = kept
				return nil
			})
			action = "已下线该账号的其他会话"
		default:
			action = "该事件没有自动修复动作"
		}
	}
	s.Sec.SetHandled(ev.ID)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "security_handle", ev.ID, r, nil)
	okMsg(w, action, map[string]any{"action": action})
}
