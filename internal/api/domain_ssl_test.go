package api

import (
	"reflect"
	"testing"

	"hellopanel/internal/store"
)

func TestSiteCreateDomainKeepsInputOnly(t *testing.T) {
	domains, err := normalizeSiteDomains("example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"example.com"}; !reflect.DeepEqual(domains, want) {
		t.Fatalf("new site domains = %v, want %v", domains, want)
	}
}

func TestCertificateDomainsCanBeSingleOrSubset(t *testing.T) {
	site := &store.Site{Domain: "example.com", Domains: []string{"example.com", "www.example.com"}}

	single, err := selectedSiteDomains(site, []string{"example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"example.com"}; !reflect.DeepEqual(single, want) {
		t.Fatalf("single-domain selection = %v, want %v", single, want)
	}

	aliasOnly, err := selectedSiteDomains(site, []string{"www.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"www.example.com"}; !reflect.DeepEqual(aliasOnly, want) {
		t.Fatalf("alias-only selection = %v, want %v", aliasOnly, want)
	}

	fallback, err := selectedSiteDomains(site, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"example.com"}; !reflect.DeepEqual(fallback, want) {
		t.Fatalf("default selection = %v, want %v", fallback, want)
	}
}
