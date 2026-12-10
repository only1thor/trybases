package install

import "testing"

func TestConfigURLFor(t *testing.T) {
	t.Parallel()
	if got := (Config{}).URLFor("marki", "marki.example.com"); got != "https://marki.example.com" {
		t.Errorf("default: got %q", got)
	}
	cfg := Config{ServiceURL: func(name, _ string) string { return "http://localhost:8000/s/" + name + "/" }}
	if got := cfg.URLFor("marki", "marki.localhost"); got != "http://localhost:8000/s/marki/" {
		t.Errorf("override: got %q", got)
	}
}
