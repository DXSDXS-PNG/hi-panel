package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"hellopanel/internal/sslcert"
)

// EnsureSelfSigned 确保自签证书存在且未接近过期，返回证书与私钥路径。
// 面板默认使用 HTTPS，自签证书需要用户在浏览器里点一次「继续访问」。
func EnsureSelfSigned(certPath, keyPath string, hosts []string) error {
	if certOK(certPath, keyPath) {
		return nil
	}
	certPEM, keyPEM, err := GenerateSelfSigned(hosts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	return nil
}

func certOK(certPath, keyPath string) bool {
	if _, err := os.Stat(keyPath); err != nil {
		return false
	}
	expire, err := sslcert.ReadExpiry(certPath)
	if err != nil {
		return false
	}
	return time.Until(expire) > 30*24*time.Hour
}

// GenerateSelfSigned 生成 ECDSA P-256 自签证书（含本机 IP 与主机名 SAN）。
func GenerateSelfSigned(hosts []string) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	cn := "hello-panel.local"
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"HelloPanel"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(3, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	addHost := func(h string) {
		if h == "" {
			return
		}
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
			return
		}
		for _, existing := range tmpl.DNSNames {
			if existing == h {
				return
			}
		}
		tmpl.DNSNames = append(tmpl.DNSNames, h)
	}
	addHost("localhost")
	addHost("127.0.0.1")
	addHost("::1")
	for _, h := range hosts {
		addHost(h)
	}
	if len(tmpl.DNSNames) == 0 {
		tmpl.DNSNames = []string{cn}
	} else {
		tmpl.Subject.CommonName = tmpl.DNSNames[0]
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if certPEM == nil || keyPEM == nil {
		return nil, nil, errors.New("生成证书失败")
	}
	return certPEM, keyPEM, nil
}

// SelfSignedHosts 返回自签证书应包含的主机名与 IP。
func SelfSignedHosts() []string {
	hosts := []string{}
	if host, err := os.Hostname(); err == nil {
		hosts = append(hosts, host)
	}
	return append(hosts, sslcert.LocalIPs()...)
}
