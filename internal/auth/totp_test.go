package auth

import (
	"testing"
	"time"
)

func TestTOTPVerify(t *testing.T) {
	secret, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	code, err := TOTPCode(secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := VerifyTOTP(secret, code, now); !ok {
		t.Fatal("valid TOTP code rejected")
	}
	if _, ok := VerifyTOTP(secret, "000000", now); ok {
		t.Fatal("invalid TOTP code accepted")
	}
}
