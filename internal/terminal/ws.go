package terminal

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// 最小可用的 WebSocket 服务端实现（RFC 6455），只依赖标准库。
// 面板只需要「浏览器 ↔ 服务器」的单条文本 / 二进制通道，不需要扩展协商。

const (
	opContinuation = 0x0
	opText         = 0x1
	opBinary       = 0x2
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xA

	maxMessageSize = 1 << 20
	wsGUID         = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
)

// Conn 是一条已升级的 WebSocket 连接。
type Conn struct {
	nc net.Conn
	br *bufio.Reader

	writeMu sync.Mutex
	closed  bool
	closeMu sync.Mutex
}

// Upgrade 完成 WebSocket 握手。
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if r.Method != http.MethodGet {
		return nil, errors.New("WebSocket 只支持 GET")
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("缺少 Upgrade: websocket")
	}
	if !headerHasToken(r.Header.Get("Connection"), "upgrade") {
		return nil, errors.New("缺少 Connection: Upgrade")
	}
	if r.Header.Get("Sec-WebSocket-Version") != "13" {
		return nil, errors.New("只支持 WebSocket 版本 13")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, errors.New("缺少 Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("当前连接不支持 WebSocket（请确认没有经过反向代理）")
	}
	nc, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	_ = nc.SetDeadline(time.Time{})
	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := brw.WriteString(resp); err != nil {
		_ = nc.Close()
		return nil, err
	}
	if err := brw.Flush(); err != nil {
		_ = nc.Close()
		return nil, err
	}
	return &Conn{nc: nc, br: brw.Reader}, nil
}

func headerHasToken(h, token string) bool {
	for _, p := range strings.Split(h, ",") {
		if strings.EqualFold(strings.TrimSpace(p), token) {
			return true
		}
	}
	return false
}

// Read 读取一条完整消息（自动处理分片、ping/pong、close）。
func (c *Conn) Read() (opcode byte, payload []byte, err error) {
	var msgOp byte
	for {
		fin, op, data, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case opPing:
			_ = c.write(opPong, data)
			continue
		case opPong:
			continue
		case opClose:
			return 0, nil, io.EOF
		case opText, opBinary:
			if msgOp != 0 {
				return 0, nil, errors.New("WebSocket 协议错误：消息嵌套")
			}
			msgOp = op
			payload = data
		case opContinuation:
			if msgOp == 0 {
				return 0, nil, errors.New("WebSocket 协议错误：非法的续帧")
			}
			payload = append(payload, data...)
		default:
			return 0, nil, fmt.Errorf("WebSocket 协议错误：未知操作码 %d", op)
		}
		if len(payload) > maxMessageSize {
			return 0, nil, errors.New("消息过大")
		}
		if fin {
			if msgOp == 0 {
				return 0, nil, errors.New("WebSocket 协议错误：空的结束帧")
			}
			return msgOp, payload, nil
		}
	}
}

func (c *Conn) readFrame() (fin bool, op byte, payload []byte, err error) {
	var head [2]byte
	if _, err := io.ReadFull(c.br, head[:]); err != nil {
		return false, 0, nil, err
	}
	fin = head[0]&0x80 != 0
	if head[0]&0x70 != 0 {
		return false, 0, nil, errors.New("不支持 WebSocket 扩展")
	}
	op = head[0] & 0x0f
	masked := head[1]&0x80 != 0
	length := uint64(head[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > maxMessageSize {
		return false, 0, nil, errors.New("消息过大")
	}
	if !masked {
		return false, 0, nil, errors.New("客户端消息必须使用掩码")
	}
	var mask [4]byte
	if _, err := io.ReadFull(c.br, mask[:]); err != nil {
		return false, 0, nil, err
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(c.br, payload); err != nil {
		return false, 0, nil, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	if op >= opClose && (!fin || length > 125) {
		return false, 0, nil, errors.New("WebSocket 协议错误：控制帧格式非法")
	}
	return fin, op, payload, nil
}

// WriteText 发送文本消息。
func (c *Conn) WriteText(b []byte) error { return c.write(opText, b) }

// WriteBinary 发送二进制消息（终端输出用它，避免 UTF-8 边界被截断）。
func (c *Conn) WriteBinary(b []byte) error { return c.write(opBinary, b) }

func (c *Conn) write(op byte, data []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.closeMu.Lock()
	closed := c.closed
	c.closeMu.Unlock()
	if closed {
		return io.ErrClosedPipe
	}
	return c.writeFrameLocked(op, data)
}

// writeFrameLocked 写帧；调用方必须已持有 writeMu。
func (c *Conn) writeFrameLocked(op byte, data []byte) error {
	header := make([]byte, 0, 10)
	header = append(header, 0x80|op)
	switch {
	case len(data) < 126:
		header = append(header, byte(len(data)))
	case len(data) <= 0xffff:
		header = append(header, 126, byte(len(data)>>8), byte(len(data)))
	default:
		header = append(header, 127, 0, 0, 0, 0,
			byte(len(data)>>24), byte(len(data)>>16), byte(len(data)>>8), byte(len(data)))
	}
	buf := make([]byte, 0, len(header)+len(data))
	buf = append(buf, header...)
	buf = append(buf, data...)
	_, err := c.nc.Write(buf)
	return err
}

// Ping 发送心跳。
func (c *Conn) Ping() error { return c.write(opPing, nil) }

// Close 发送关闭帧并关闭底层连接。
func (c *Conn) Close(code uint16, reason string) {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return
	}
	c.closed = true
	c.closeMu.Unlock()
	payload := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(payload[:2], code)
	copy(payload[2:], reason)
	c.writeMu.Lock()
	_ = c.writeFrameLocked(opClose, payload)
	_ = c.nc.Close()
	c.writeMu.Unlock()
}

// SetReadDeadline 允许上层设置读超时（用于空闲回收）。
func (c *Conn) SetReadDeadline(t time.Time) error { return c.nc.SetReadDeadline(t) }
