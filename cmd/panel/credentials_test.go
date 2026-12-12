package main

import (
	"strings"
	"testing"

	"hellopanel/internal/auth"
)

func TestGeneratedCredentials(t *testing.T) {
	for i := 0; i < 200; i++ {
		u := GenerateUsername(10)
		if len(u) != 10 || !usernameReForInstall(u) {
			t.Fatalf("bad username %q", u)
		}
		p := GenerateLoginPassword(10, u)
		if len(p) != 10 {
			t.Fatalf("bad password length %q", p)
		}
		if strings.Contains(strings.ToLower(p), strings.ToLower(u)) {
			t.Fatalf("password contains username: %q / %q", p, u)
		}
		if err := auth.ValidatePassword(p, u); err != nil {
			t.Fatalf("password rejected: %q: %v", p, err)
		}
		for _, r := range p {
			if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') {
				t.Fatalf("password has non-alnum %q", p)
			}
		}
	}
}
