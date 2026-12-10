package appstore

import (
	"context"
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
