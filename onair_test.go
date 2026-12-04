package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// radiosJSON is Wavelog's radio list for a club with two rigs, the IC-7300 the fresher one.
const radiosJSON = `{"data":[` +
	`{"id":3,"radio":"FT-950","frequency":7074000,"frequency_rx":null,"mode":"CW","mode_rx":null,"power":null,"prop_mode":null,"sat_name":null,"updated_at":"2026-06-16 17:00:00"},` +
	`{"id":4,"radio":"IC-7300","frequency":14205500,"frequency_rx":null,"mode":"SSB","mode_rx":null,"power":100,"prop_mode":null,"sat_name":null,"updated_at":"2026-06-16 17:06:00"}]}`

const setOnAir = `POST /on-air {"frequency":"14.2055","mode":"SSB"}`

// at is a moment d after the IC-7300 last reported its state.
func at(d time.Duration) time.Time { return time.Date(2026, 6, 16, 17, 6, 0, 0, time.UTC).Add(d) }

func TestOnAir(t *testing.T) {
	// club starts a runner whose Wavelog knows the two rigs, with -on-air on.
	club := func(t *testing.T, code int, configure func(*config)) (*runner, *recorder, *fakes) {
		t.Helper()
		f := newFakes(t, code, nil)
		must(t, os.WriteFile(filepath.Join(f.dir, "radios.json"), []byte(radiosJSON), 0o600))
		cfg := f.cfg
		cfg.onAir = true
		if configure != nil {
			configure(&cfg)
		}
		r, rec := f.runner(t, cfg)
		return r, rec, f
	}

	t.Run("a fresh radio is published once and withdrawn when stale", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, nil)
		for _, age := range []time.Duration{20 * time.Second, 4 * time.Minute, 6 * time.Minute, 7 * time.Minute} {
			must(t, r.updateOnAir(context.Background(), at(age)))
		}
		assertLines(t, filepath.Join(f.dir, "yota"), setOnAir, "DELETE /on-air")
		assertReport(t, rec,
			"on-air: set 14.2055 MHz SSB (radio IC-7300 updated 20s ago)",
			"on-air: clear (radio IC-7300 updated 6m0s ago)")
	})

	t.Run("a daemon also reports the ticks on which nothing changed", func(t *testing.T) {
		r, rec, _ := club(t, http.StatusOK, nil)
		r.heartbeat = true
		for _, age := range []time.Duration{20 * time.Second, 40 * time.Second, 6 * time.Minute, 7 * time.Minute} {
			must(t, r.updateOnAir(context.Background(), at(age)))
		}
		assertReport(t, rec,
			"on-air: set 14.2055 MHz SSB (radio IC-7300 updated 20s ago)",
			"on-air: still QRV, 14.2055 MHz SSB (radio IC-7300 updated 40s ago)",
			"on-air: clear (radio IC-7300 updated 6m0s ago)",
			"on-air: nobody QRV, radio IC-7300 updated 7m0s ago")
	})

	t.Run("a start while already QRT still withdraws, once", func(t *testing.T) {
		r, _, f := club(t, http.StatusOK, nil)
		must(t, r.updateOnAir(context.Background(), at(6*time.Minute)))
		must(t, r.updateOnAir(context.Background(), at(7*time.Minute)))
		assertLines(t, filepath.Join(f.dir, "yota"), "DELETE /on-air")
	})

	t.Run("a 404 on withdraw is fine", func(t *testing.T) {
		r, rec, f := club(t, http.StatusNotFound, nil)
		must(t, r.updateOnAir(context.Background(), at(6*time.Minute)))
		assertLines(t, filepath.Join(f.dir, "yota"), "DELETE /on-air")
		assertReport(t, rec, "on-air: clear (radio IC-7300 updated 6m0s ago)")
	})

	t.Run("dry-run prints the decision and sends nothing", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, func(c *config) { c.dryRun = true })
		must(t, r.updateOnAir(context.Background(), at(20*time.Second)))
		must(t, r.updateOnAir(context.Background(), at(6*time.Minute)))
		assertLines(t, filepath.Join(f.dir, "yota"))
		assertReport(t, rec,
			"dry-run: on-air: would set 14.2055 MHz SSB (radio IC-7300 updated 20s ago)",
			"dry-run: on-air: would clear (radio IC-7300 updated 6m0s ago)")
	})

	t.Run("without -on-air Wavelog is not asked", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, func(c *config) { c.onAir = false })
		must(t, r.updateOnAir(context.Background(), at(20*time.Second)))
		assertLines(t, filepath.Join(f.dir, "radios"))
		assertReport(t, rec)
	})

	t.Run("no radio at all clears the on-air state", func(t *testing.T) {
		f := newFakes(t, http.StatusOK, nil) // no radios.json: Wavelog knows no rig
		cfg := f.cfg
		cfg.onAir = true
		r, rec := f.runner(t, cfg)
		must(t, r.updateOnAir(context.Background(), at(time.Second)))
		assertLines(t, filepath.Join(f.dir, "yota"), "DELETE /on-air")
		assertReport(t, rec, "on-air: clear (no radio known to Wavelog)")
	})
}
