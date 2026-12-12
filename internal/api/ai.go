package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// handleAITest 只验证 DeepSeek（OpenAI 兼容）接口和 API Key，不消耗对话 token。
func (s *Server) handleAITest(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.AI
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请先填写 DeepSeek API Key")
		return
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.deepseek.com"
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/models", nil)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "AI 接口地址不正确")
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fail(w, http.StatusBadGateway, CodeCommand, "连接 AI 接口失败："+err.Error())
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		msg := strings.TrimSpace(e.Error.Message)
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		fail(w, http.StatusBadGateway, CodeCommand, "AI 接口返回错误："+msg)
		return
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	models := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	okMsg(w, "AI 接口连接成功", map[string]any{"model": cfg.Model, "models": models})
}
