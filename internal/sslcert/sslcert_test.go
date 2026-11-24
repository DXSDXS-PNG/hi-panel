package sslcert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hellopanel/internal/config"
)

func writeTestCert(t *testing.T, dnsNames []string, notAfter time.Time) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: dnsNames[0]},
		DNSNames:     dnsNames,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fullchain.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadExpiry(t *testing.T) {
	expire := time.Now().Add(60 * 24 * time.Hour).Truncate(time.Second)
	path := writeTestCert(t, []string{"example.com", "www.example.com"}, expire)
	got, err := ReadExpiry(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(expire) {
		t.Fatalf("expiry mismatch: got %v want %v", got, expire)
	}
	if days := FormatDaysLeft(got); days < 59 || days > 60 {
		t.Fatalf("unexpected days left: %d", days)
	}
}

func TestReadCertInfo(t *testing.T) {
	path := writeTestCert(t, []string{"a.example.com", "b.example.com"}, time.Now().Add(24*time.Hour))
	names, _, err := ReadCertInfo(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "a.example.com" || names[1] != "b.example.com" {
		t.Fatalf("unexpected names: %v", names)
	}
}

func TestReadExpiryInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bogus.pem")
	if err := os.WriteFile(path, []byte("not a cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadExpiry(path); err == nil {
		t.Fatal("invalid certificate must return an error")
	}
}

func TestAcmePathAndAvailability(t *testing.T) {
	home := t.TempDir()
	script := filepath.Join(home, "acme.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(config.Acme{Enabled: true, Home: home, CA: "letsencrypt", Webroot: "/www"}, t.TempDir())
	if got := m.AcmePath(); got != script {
		t.Fatalf("AcmePath=%q want %q", got, script)
	}
	if ok, msg := m.Available(); !ok {
		t.Fatalf("should be available: %s", msg)
	}
	m2 := New(config.Acme{Enabled: false}, t.TempDir())
	if ok, _ := m2.Available(); ok {
		t.Fatal("disabled acme should not be available")
	}
}

func TestCAFlag(t *testing.T) {
	cases := map[string]string{
		"letsencrypt":                        "letsencrypt",
		"zerossl":                            "zerossl",
		"buypass":                            "buypass",
		"google":                             "google",
		"https://acme.example.com/directory": "https://acme.example.com/directory",
	}
	for ca, want := range cases {
		m := New(config.Acme{Enabled: true, CA: ca}, t.TempDir())
		if got := m.CAFlag(); got != want {
			t.Errorf("CAFlag(%q)=%q want %q", ca, got, want)
		}
	}
}

func TestShellQuote(t *testing.T) {
	if got := shellQuote("a'b"); got != `'a'\''b'` {
		t.Fatalf("unexpected quote: %s", got)
	}
}
