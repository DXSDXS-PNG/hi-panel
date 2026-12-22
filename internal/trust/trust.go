// Package trust verifies signed remote manifests used by the panel updater and app store.
//
// The signing private key lives only in the private release/admin service.
// This package embeds the matching Ed25519 public key.
package trust

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// PublicKeyB64 is the raw 32-byte Ed25519 public key, base64 encoded.
const PublicKeyB64 = "GZ2rq1d88AB5tH/zrLeLOevPakPfiYYOgHOegP7yD8g="

// Envelope is the wire format for a signed remote payload.
// Data is signed byte-for-byte exactly as it is served; do not re-marshal it before verify.
type Envelope struct {
	Data      json.RawMessage `json:"data"`
	Signature string          `json:"signature"`
}

// VerifyEnvelope verifies a signed JSON envelope and returns the raw data bytes.
func VerifyEnvelope(raw []byte) ([]byte, error) {
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("远程签名清单格式错误：%w", err)
	}
	if len(env.Data) == 0 {
		return nil, errors.New("远程清单缺少 data")
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return nil, errors.New("远程清单签名格式错误")
	}
	pub, err := PublicKey()
	if err != nil {
		return nil, err
	}
	if len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, env.Data, sig) {
		return nil, errors.New("远程清单签名校验失败")
	}
	return env.Data, nil
}

// PublicKey returns the decoded public key.
func PublicKey() (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(PublicKeyB64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("公钥配置无效")
	}
	return ed25519.PublicKey(raw), nil
}
