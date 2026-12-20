package appstore

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestDefinitionsHavePackages(t *testing.T) {
	ids := map[string]bool{}
	for _, d := range defs {
		ids[d.ID] = true
		for _, pm := range []string{"apt", "dnf", "yum"} {
			if d.Packages[pm] == "" {
				t.Errorf("%s missing %s package", d.ID, pm)
			}
		}
	}
	for _, id := range []string{"nginx", "php", "mariadb", "redis"} {
		if !ids[id] {
			t.Errorf("missing definition %s", id)
		}
	}
}

func TestControlRejectsUnknownAction(t *testing.T) {
	m := New()
	if _, err := m.Control(context.Background(), "nginx", "rm -rf"); err == nil {
		t.Fatal("unsupported action must be rejected")
	}
}

func TestVersionRegex(t *testing.T) {
	cases := map[string]string{
		"nginx version: nginx/1.30.6": "1.30.6",
		"PHP 8.2.29 (fpm-fcgi)":       "8.2.29",
		"mysqld  Ver 10.11.6-MariaDB": "10.11.6",
		"Redis server v=7.0.15":       "7.0.15",
	}
	for in, want := range cases {
		if got := semverRe.FindString(in); got != want {
			t.Errorf("%q => %q, want %q", in, got, want)
		}
	}
}

func TestPHPExtensionNormalization(t *testing.T) {
	got := normalizeExtensions([]string{" Redis ", "pdo_mysql", "redis", ""})
	want := []string{"pdo_mysql", "redis"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestPHPDockerfile(t *testing.T) {
	df := phpDockerfile("8.3", []string{"pdo_mysql", "gd", "redis"})
	for _, want := range []string{"FROM docker.io/library/php:8.3-fpm", "docker-php-ext-install", "docker-php-ext-configure gd", "pecl install redis"} {
		if !strings.Contains(df, want) {
			t.Errorf("dockerfile missing %q:\n%s", want, df)
		}
	}
	if strings.Contains(df, "mysqli") {
		t.Errorf("unselected extension leaked into dockerfile:\n%s", df)
	}
}

func TestStartPHPInstallValidation(t *testing.T) {
	m := New()
	if _, err := m.StartPHPInstall(PHPInstallOptions{Version: "9.9", Port: 9001}); err == nil {
		t.Fatal("unsupported version must be rejected")
	}
	if _, err := m.StartPHPInstall(PHPInstallOptions{Version: "8.3", Port: 80}); err == nil {
		t.Fatal("privileged port must be rejected")
	}
	if _, err := m.StartPHPInstall(PHPInstallOptions{Version: "8.3", Port: 9001, Extensions: []string{"evil"}}); err == nil {
		t.Fatal("unsupported extension must be rejected")
	}
}

func TestControlPHPRejectsForeignContainer(t *testing.T) {
	m := New()
	if _, err := m.ControlPHP(context.Background(), "some-other-container", "stop"); err == nil {
		t.Fatal("foreign container must be rejected")
	}
}

func TestCheckPHPPortRange(t *testing.T) {
	m := New()
	for _, port := range []int{0, 80, 70000} {
		available, suggested := m.CheckPHPPort(port)
		if available {
			t.Errorf("invalid port %d reported available", port)
		}
		if suggested < 1024 || suggested > 65535 {
			t.Errorf("suggested port out of range: %d", suggested)
		}
	}
}

func TestNextFreePHPSkipsBusyPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	if busy < 1024 {
		t.Skip("ephemeral port below 1024")
	}
	m := New()
	if got := m.NextFreePHP(busy); got == busy {
		t.Fatalf("busy port %d was suggested", busy)
	}
}
