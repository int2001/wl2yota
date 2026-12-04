package main

import (
	"strings"
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	t.Chdir(t.TempDir()) // a directory without a .env, so the hint stays the plain one
	complete := config{wavelogURL: "https://log.example.com/", wavelogToken: "wl2_x", yotaToken: "y"}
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

	for name, cfg := range map[string]config{
		"too short -every": {wavelogURL: complete.wavelogURL, wavelogToken: "wl2_x", yotaToken: "y", every: 30 * time.Second},
		"relative URL":     {wavelogURL: "log.example.com", wavelogToken: "wl2_x", yotaToken: "y"},
	} {
		if err := cfg.validate(); err == nil {
			t.Errorf("%s: want the configuration rejected", name)
		}
	}
}
