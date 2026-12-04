package main

import (
	"strings"
	"testing"
	"time"
)

func TestYOTAEndpoints(t *testing.T) {
	// Pins the URL this tool was built against; a silent change would push QSOs nowhere.
	if got := yotaBaseURL("dq0yota") + uploadPath; got != "https://events.ham-yota.com/api/stations/dq0yota/adif/upload" {
		t.Errorf("YOTA upload URL changed: %s", got)
	}
}

func TestValidate(t *testing.T) {
	t.Chdir(t.TempDir()) // a directory without a .env, so the hint stays the plain one
	complete := config{wavelogURL: "https://log.example.com/", wavelogToken: "wl2_x", yotaToken: "y", yotaStation: "dq0yota"}
	if err := complete.validate(); err != nil {
		t.Errorf("a complete configuration must pass, got %v", err)
	}

	dry := complete
	dry.dryRun, dry.yotaToken = true, ""
	if err := dry.validate(); err != nil {
		t.Errorf("-dry-run needs no YOTA token, got %v", err)
	}

	err := (config{}).validate()
	for _, want := range []string{"-wavelog-url (or env WAVELOG_URL)", "-wavelog-token (or env WAVELOG_TOKEN)", "-yota-token (or env YOTA_TOKEN)"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want the error to name %q, got %v", want, err)
		}
	}

	for name, change := range map[string]func(*config){
		"too short -every": func(c *config) { c.every = 30 * time.Second },
		"relative URL":     func(c *config) { c.wavelogURL = "log.example.com" },
		"a URL as station": func(c *config) { c.yotaStation = "https://events.ham-yota.com/api/stations/dq0yota" },
	} {
		cfg := complete
		change(&cfg)
		if err := cfg.validate(); err == nil {
			t.Errorf("%s: want the configuration rejected", name)
		}
	}
}
