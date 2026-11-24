package terminal

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

type ptySession interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
	Wait() error
	Pid() int
}

// Handler 把一条 WebSocket 连接接到本机 shell 上。
type Handler struct {
	Shell string
	Idle  time.Duration
}

type clientMsg struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// ServeHTTP 处理 /api/terminal/ws 请求（调用方已完成鉴权与 Origin 校验）。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := Upgrade(w, r)
	if err != nil {
		http.Error(w, "WebSocket 握手失败："+err.Error(), http.StatusBadRequest)
		return
	}
	defer conn.Close(1001, "bye")

	shell := h.Shell
	if shell == "" {
		shell = defaultShell()
	}
	p, err := startPTY(shell)
	if err != nil {
		_ = conn.WriteText(mustJSON(map[string]any{"type": "error", "message": "无法启动终端：" + err.Error()}))
		return
	}
	defer p.Close()

	_ = conn.WriteText(mustJSON(map[string]any{
		"type":  "ready",
		"shell": shell,
		"pid":   p.Pid(),
	}))

	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }

	// 终端输出 → WebSocket
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				if werr := conn.WriteBinary(buf[:n]); werr != nil {
					stop()
					return
				}
			}
			if err != nil {
				break
			}
		}
		_ = conn.WriteText(mustJSON(map[string]any{"type": "exit"}))
		stop()
		conn.Close(1000, "shell exited")
	}()

	// 心跳
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if conn.Ping() != nil {
					return
				}
			}
		}
	}()

	if h.Idle > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(h.Idle))
	}

	// 浏览器输入 → 终端
	for {
		op, data, err := conn.Read()
		if err != nil {
			break
		}
		if h.Idle > 0 {
			_ = conn.SetReadDeadline(time.Now().Add(h.Idle))
		}
		switch op {
		case opText:
			var msg clientMsg
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			switch msg.Type {
			case "input":
				if len(msg.Data) > 64*1024 {
					continue
				}
				_, _ = io.WriteString(p, msg.Data)
			case "resize":
				if msg.Cols > 0 && msg.Rows > 0 {
					_ = p.Resize(msg.Cols, msg.Rows)
				}
			}
		case opBinary:
			if len(data) <= 64*1024 {
				_, _ = p.Write(data)
			}
		}
	}
	_ = p.Close()
	stop()
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"type":"error","message":"内部编码错误"}`)
	}
	return b
}
