package services

import (
	"testing"

	"bases/internal/install"
)

func TestServiceLink(t *testing.T) {
	t.Parallel()
	href, shown := serviceLink(install.Config{}, "marki", "marki.example.com")
	if href != "https://marki.example.com" || shown != "marki.example.com" {
		t.Errorf("subdomain: got %q, %q", href, shown)
	}
	guest := install.Config{ServiceURL: func(name, _ string) string { return "http://localhost:8000/s/" + name + "/" }}
	href, shown = serviceLink(guest, "marki", "marki.localhost")
	if href != "http://localhost:8000/s/marki/" || shown != "localhost:8000/s/marki/" {
		t.Errorf("guest: got %q, %q", href, shown)
	}
}
