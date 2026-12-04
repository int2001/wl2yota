package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// radiosJSON is Wavelog's radio list for a club with two rigs, the IC-7300 the fresher
// one. The FT-950's frequency is text and the IC-7300's a number: Wavelog sends both.
const radiosJSON = `{"data":[` +
	`{"id":3,"radio":"FT-950","frequency":"7074000","frequency_rx":null,"mode":"CW","mode_rx":null,"power":null,"prop_mode":null,"sat_name":null,"updated_at":"2026-06-16 17:00:00"},` +
	`{"id":4,"radio":"IC-7300","frequency":14205500,"frequency_rx":null,"mode":"SSB","mode_rx":null,"power":100,"prop_mode":null,"sat_name":null,"updated_at":"2026-06-16 17:06:00"}]}`

const setOnAir = `POST /on-air {"frequency":"14.2055","mode":"SSB"}`

// qsoJSON is Wavelog's answer when asked for the newest QSO, a contact from started to
// ended, with the frequency as text the way the live API sends it.
func qsoJSON(started, ended string) string {
	return fmt.Sprintf(`{"data":[{"id":4886,"call":"DL1ABC","freq":"14205500","mode":"SSB","submode":"LSB","qso_date":%q,"qso_date_off":%q}]}`, started, ended)
}

// at is a moment d after the IC-7300 last reported its state.
func at(d time.Duration) time.Time { return time.Date(2026, 6, 16, 17, 6, 0, 0, time.UTC).Add(d) }

func TestOnAir(t *testing.T) {
	// club starts a runner whose Wavelog knows the two rigs, with -on-air on, and hands
	// back everything it reports and the directory of the fake's canned answers.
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
	// serve makes the fake Wavelog answer the newest-QSO request with a canned file.
	serve := func(t *testing.T, f *fakes, name, answer string) {
		t.Helper()
		must(t, os.WriteFile(filepath.Join(f.dir, name), []byte(answer), 0o600))
	}
	// tick is updateOnAir at a moment d after the IC-7300's last state.
	tick := func(r *runner, d time.Duration) error { return r.updateOnAir(context.Background(), at(d)) }

	t.Run("a fresh radio is published once and withdrawn when stale", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, nil)
		for _, age := range []time.Duration{20 * time.Second, 4 * time.Minute} {
			must(t, tick(r, age))
		}
		assertLines(t, filepath.Join(f.dir, "requests")) // a fresh radio needs no QSO lookup
		must(t, tick(r, 6*time.Minute))
		must(t, tick(r, 7*time.Minute))
		assertLines(t, filepath.Join(f.dir, "yota"), setOnAir, "DELETE /on-air")
		assertReport(t, rec,
			"on-air: set 14.2055 MHz SSB (radio IC-7300 updated 20s ago)",
			"on-air: clear (radio IC-7300 updated 6m0s ago, no QSO in the log)")
	})

	t.Run("a daemon also reports the ticks on which nothing changed", func(t *testing.T) {
		r, rec, _ := club(t, http.StatusOK, nil)
		r.heartbeat = true
		for _, age := range []time.Duration{20 * time.Second, 40 * time.Second, 6 * time.Minute, 7 * time.Minute} {
			must(t, tick(r, age))
		}
		assertReport(t, rec,
			"on-air: set 14.2055 MHz SSB (radio IC-7300 updated 20s ago)",
			"on-air: still QRV, 14.2055 MHz SSB (radio IC-7300 updated 40s ago)",
			"on-air: clear (radio IC-7300 updated 6m0s ago, no QSO in the log)",
			"on-air: nobody QRV, radio IC-7300 updated 7m0s ago, no QSO in the log")
	})

	t.Run("a stale radio falls back to a QSO that ended recently", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, nil)
		serve(t, f, "qso.json", qsoJSON("2026-06-16 17:00:00", "2026-06-16 17:10:00")) // a long ragchew
		must(t, tick(r, 6*time.Minute))
		must(t, tick(r, 11*time.Minute))
		assertLines(t, filepath.Join(f.dir, "yota"), setOnAir, "DELETE /on-air")
		assertReport(t, rec,
			"on-air: set 14.2055 MHz SSB (last QSO with DL1ABC 2m0s ago)", // fresh by its end, not its start
			"on-air: clear (radio IC-7300 updated 11m0s ago, last QSO with DL1ABC 7m0s ago)")
	})

	t.Run("a fresh radio without a mode falls back to the QSO too", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, nil)
		serve(t, f, "radios.json", `{"data":[{"id":4,"radio":"IC-7300","frequency":14205500,"mode":null,"updated_at":"2026-06-16 17:06:00"}]}`)
		serve(t, f, "qso.json", qsoJSON("2026-06-16 17:04:00", "2026-06-16 17:05:40"))
		must(t, tick(r, 20*time.Second))
		assertLines(t, filepath.Join(f.dir, "yota"), setOnAir)
		assertReport(t, rec, "on-air: set 14.2055 MHz SSB (last QSO with DL1ABC 40s ago)")
	})

	t.Run("a stale radio and an old QSO clear the entry", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, nil)
		serve(t, f, "qso.json", qsoJSON("2026-06-16 16:30:00", "2026-06-16 16:40:00"))
		must(t, tick(r, 6*time.Minute))
		assertLines(t, filepath.Join(f.dir, "yota"), "DELETE /on-air")
		assertReport(t, rec, "on-air: clear (radio IC-7300 updated 6m0s ago, last QSO with DL1ABC 32m0s ago)")
	})

	t.Run("the QSO lookup honours -station-id", func(t *testing.T) {
		r, _, f := club(t, http.StatusOK, func(c *config) { c.stationID = "3,7" })
		must(t, tick(r, 6*time.Minute))
		assertLines(t, filepath.Join(f.dir, "requests"), "limit=1&station_id=3%2C7")
	})

	t.Run("a start while already QRT still withdraws, once", func(t *testing.T) {
		r, _, f := club(t, http.StatusOK, nil)
		must(t, tick(r, 6*time.Minute))
		must(t, tick(r, 7*time.Minute))
		assertLines(t, filepath.Join(f.dir, "yota"), "DELETE /on-air")
	})

	t.Run("a 404 on withdraw is fine", func(t *testing.T) {
		r, rec, f := club(t, http.StatusNotFound, nil)
		must(t, tick(r, 6*time.Minute))
		assertLines(t, filepath.Join(f.dir, "yota"), "DELETE /on-air")
		assertReport(t, rec, "on-air: clear (radio IC-7300 updated 6m0s ago, no QSO in the log)")
	})

	t.Run("dry-run prints the decision and sends nothing", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, func(c *config) { c.dryRun = true })
		must(t, tick(r, 20*time.Second))
		must(t, tick(r, 6*time.Minute))
		assertLines(t, filepath.Join(f.dir, "yota"))
		assertReport(t, rec,
			"dry-run: on-air: would set 14.2055 MHz SSB (radio IC-7300 updated 20s ago)",
			"dry-run: on-air: would clear (radio IC-7300 updated 6m0s ago, no QSO in the log)")
	})

	t.Run("without -on-air Wavelog is not asked", func(t *testing.T) {
		r, rec, f := club(t, http.StatusOK, func(c *config) { c.onAir = false })
		must(t, tick(r, 20*time.Second))
		assertLines(t, filepath.Join(f.dir, "radios"))
		assertLines(t, filepath.Join(f.dir, "requests"))
		assertReport(t, rec)
	})

	t.Run("no radio at all clears the on-air state", func(t *testing.T) {
		f := newFakes(t, http.StatusOK, nil) // no radios.json: Wavelog knows no rig
		cfg := f.cfg
		cfg.onAir = true
		r, rec := f.runner(t, cfg)
		must(t, r.updateOnAir(context.Background(), at(time.Second)))
		assertLines(t, filepath.Join(f.dir, "yota"), "DELETE /on-air")
		assertReport(t, rec, "on-air: clear (no radio known to Wavelog, no QSO in the log)")
	})
}
