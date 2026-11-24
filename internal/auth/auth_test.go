package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("HelloPanel2026!x")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if !VerifyPassword(hash, "HelloPanel2026!x") {
		t.Fatal("correct password should verify")
	}
	if VerifyPassword(hash, "HelloPanel2026!y") {
		t.Fatal("wrong password must not verify")
	}
	if VerifyPassword("garbage", "HelloPanel2026!x") {
		t.Fatal("garbage hash must not verify")
	}
}

func TestHashPasswordSaltsDiffer(t *testing.T) {
	a, _ := HashPassword("HelloPanel2026!x")
	b, _ := HashPassword("HelloPanel2026!x")
	if a == b {
		t.Fatal("same password should produce different hashes (random salt)")
	}
}

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		pw   string
		want bool
	}{
		{"short1!", false},
		{"12345678", false},
		{"admin", false},
		{"11111111", false},
		{"Admin12345", false}, // 命中太弱列表
		{"HelloPanel2026!x", true},
		{"aVeryLongPassword_2026", true},
	}
	for _, c := range cases {
		err := ValidatePassword(c.pw, "admin")
		if (err == nil) != c.want {
			t.Errorf("ValidatePassword(%q) err=%v, want ok=%v", c.pw, err, c.want)
		}
	}
}

func TestLimiterLocksAfterFiveFailures(t *testing.T) {
	l := NewLimiter()
	defer l.Close()
	for i := 0; i < MaxLoginFail-1; i++ {
		locked, _ := l.Fail("1.2.3.4")
		if locked {
			t.Fatalf("locked too early at attempt %d", i+1)
		}
		if ok, _ := l.Allowed("1.2.3.4"); !ok {
			t.Fatalf("should still be allowed at attempt %d", i+1)
		}
	}
	locked, remaining := l.Fail("1.2.3.4")
	if !locked || remaining != 0 {
		t.Fatal("5th failure should lock the IP")
	}
	if ok, wait := l.Allowed("1.2.3.4"); ok || wait <= 0 {
		t.Fatal("locked IP should be rejected with a wait duration")
	}
	// 其他 IP 不受影响
	if ok, _ := l.Allowed("5.6.7.8"); !ok {
		t.Fatal("other IPs must not be locked")
	}
	l.Reset("1.2.3.4")
	if ok, _ := l.Allowed("1.2.3.4"); !ok {
		t.Fatal("reset should unlock the IP")
	}
}

func TestSessionTokenHashing(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || hash == "" || token == hash {
		t.Fatal("token and hash must be non-empty and different")
	}
	if HashToken(token) != hash {
		t.Fatal("HashToken must be deterministic")
	}
	if HashToken(token+"x") == hash {
		t.Fatal("different tokens must have different hashes")
	}
}

func TestClientIP(t *testing.T) {
	if got := ClientIP("10.0.0.1:54321", "", ""); got != "10.0.0.1" {
		t.Fatalf("got %q", got)
	}
	if got := ClientIP("10.0.0.1:54321", "8.8.8.8", ""); got != "8.8.8.8" {
		t.Fatalf("got %q", got)
	}
	if got := ClientIP("10.0.0.1:54321", "", "1.1.1.1, 2.2.2.2"); got != "1.1.1.1" {
		t.Fatalf("got %q", got)
	}
}
