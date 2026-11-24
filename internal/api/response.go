package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// 统一响应结构：{code, msg, data}
// code=0 表示成功，非 0 为业务错误码，HTTP 状态码同时保持语义正确。

const (
	CodeOK           = 0
	CodeBadRequest   = 1001
	CodeUnauthorized = 1002
	CodeForbidden    = 1003
	CodeNotFound     = 1004
	CodeConflict     = 1005
	CodeTooMany      = 1006
	CodeNeedSetup    = 1007
	CodeNeedPassword = 1008
	CodeFeatureOff   = 1009
	CodeInternal     = 1500
	CodeCommand      = 2001
)

type apiResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, body apiResp) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(body)
}

// ok 返回成功响应。
func ok(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, apiResp{Code: CodeOK, Msg: "ok", Data: data})
}

// okMsg 返回带提示语的成功响应。
func okMsg(w http.ResponseWriter, msg string, data any) {
	writeJSON(w, http.StatusOK, apiResp{Code: CodeOK, Msg: msg, Data: data})
}

// fail 返回业务错误。
func fail(w http.ResponseWriter, status, code int, msg string) {
	writeJSON(w, status, apiResp{Code: code, Msg: msg})
}

// failData 返回带附加数据的业务错误（例如证书申请失败的详细日志）。
func failData(w http.ResponseWriter, status, code int, msg string, data any) {
	writeJSON(w, status, apiResp{Code: code, Msg: msg, Data: data})
}

// failErr 把 error 转成 400。
func failErr(w http.ResponseWriter, status int, err error) {
	code := CodeBadRequest
	switch status {
	case http.StatusUnauthorized:
		code = CodeUnauthorized
	case http.StatusForbidden:
		code = CodeForbidden
	case http.StatusNotFound:
		code = CodeNotFound
	case http.StatusConflict:
		code = CodeConflict
	case http.StatusTooManyRequests:
		code = CodeTooMany
	case http.StatusInternalServerError:
		code = CodeInternal
	}
	fail(w, status, code, err.Error())
}

// decodeJSON 解析请求体，限制 2MB，防止超大 JSON 拖垮内存。
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("请求内容为空")
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errors.New("请求内容过大")
		}
		return fmt.Errorf("请求格式不正确：%w", err)
	}
	return nil
}

// requireConfirm 校验写操作中的二次确认字段。
func requireConfirm(confirm bool) error {
	if !confirm {
		return errors.New("这是一个高危操作，请先确认")
	}
	return nil
}
