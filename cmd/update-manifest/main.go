// Command update-manifest builds and signs the panel's update.json asset.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type assetFlag map[string]string

func (a assetFlag) String() string { return fmt.Sprint(map[string]string(a)) }
func (a assetFlag) Set(v string) error {
	parts := strings.SplitN(v, "=", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("expect platform=file, got %q", v)
	}
	a[parts[0]] = parts[1]
	return nil
}

type asset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type manifest struct {
	Schema      int              `json:"schema"`
	Channel     string           `json:"channel"`
	Version     string           `json:"version"`
	MinVersion  string           `json:"min_version"`
	PublishedAt string           `json:"published_at"`
	Notes       string           `json:"notes"`
	Assets      map[string]asset `json:"assets"`
}

func main() {
	version := flag.String("version", "", "panel version, e.g. 0.1.14")
	channel := flag.String("channel", "stable", "update channel")
	minVersion := flag.String("min-version", "", "minimum version allowed to upgrade")
	baseURL := flag.String("base-url", "", "release asset base URL")
	notesFile := flag.String("notes-file", "", "release notes file")
	keyFile := flag.String("key-file", "", "Ed25519 private key PEM")
	outFile := flag.String("out", "update.json", "output envelope")
	assetsFlag := assetFlag{}
	flag.Var(assetsFlag, "asset", "platform=file (repeatable)")
	flag.Parse()
	if *version == "" || *baseURL == "" || *keyFile == "" || len(assetsFlag) == 0 {
		fmt.Fprintln(os.Stderr, "version, base-url, key-file and at least one asset are required")
		os.Exit(2)
	}
	keyPEM, err := os.ReadFile(*keyFile)
	must(err)
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		panic("invalid private key PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	must(err)
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		panic("private key is not Ed25519")
	}
	notes := ""
	if *notesFile != "" {
		b, err := os.ReadFile(*notesFile)
		must(err)
		notes = string(b)
	}
	assets := map[string]asset{}
	for platform, file := range assetsFlag {
		data, err := os.ReadFile(file)
		must(err)
		sum := sha256.Sum256(data)
		assets[platform] = asset{
			URL:    strings.TrimRight(*baseURL, "/") + "/" + filepath.Base(file),
			SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data)),
		}
	}
	man := manifest{
		Schema: 1, Channel: *channel, Version: strings.TrimPrefix(*version, "v"), MinVersion: *minVersion,
		PublishedAt: time.Now().UTC().Format(time.RFC3339), Notes: notes, Assets: assets,
	}
	data, err := json.MarshalIndent(man, "", "  ")
	must(err)
	sig := ed25519.Sign(priv, data)
	// Keep the exact signed bytes inside "data". Re-marshalling through
	// json.RawMessage would reformat them and invalidate the signature.
	out := []byte(`{"data":` + string(data) + `,"signature":"` + base64.StdEncoding.EncodeToString(sig) + `"}`)
	out = append(out, '\n')
	must(os.WriteFile(*outFile, out, 0o644))
	fmt.Printf("wrote %s for %s (%d assets)\n", *outFile, man.Version, len(assets))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
