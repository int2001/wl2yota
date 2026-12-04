package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// adifDoc is shaped like Wavelog's export: a header, then one field per line.
// Name and city lengths count characters, so an umlaut makes them shorter than
// the byte count, and the comment contains something that looks like a field.
const adifDoc = "Wavelog ADIF export\n<ADIF_VER:5>3.1.4\n<PROGRAMID:7>Wavelog\r\n<EOH>\n" +
	"<CALL:5>N9EAT<QSO_DATE:8>20261201<TIME_ON:6>174236<BAND:3>20m<MODE:3>FT8<FREQ:6>14.074\r\n" +
	"<NAME:6>Jürgen<COMMENT:9>a <B:3> b<GRIDSQUARE:4>EN42<OPERATOR:6>DL2XYZ<STATION_CALLSIGN:7>DQ0YOTA<EOR>\r\n" +
	"<CALL:4>W1AW<QSO_DATE:8>20261202<TIME_ON:6>080000<BAND:3>40m<MODE:3>PSK<SUBMODE:5>PSK31<FREQ:5>7.074" +
	"<GRIDSQUARE:4>EM12<STATION_CALLSIGN:6>DK0XYZ<EOR>\r\n"

// pageOf is Wavelog's answer to an export: n QSOs ending at id last, as the given ADIF.
func pageOf(n int, last int64, more bool, adif string) string {
	return fmt.Sprintf(`{"data":{"exported":%d,"lastfetchedid":%d,"adif":%q},"meta":{"has_more":%t}}`, n, last, adif, more)
}

// page is an export answer whose ADIF names the id it ends with.
func page(n int, last int64, more bool) string {
	return pageOf(n, last, more, fmt.Sprintf("<QSO up to %d><EOR>", last))
}

func TestSync(t *testing.T) {
	t.Run("uploads page by page, then only what is new", func(t *testing.T) {
		f := newFakes(t, http.StatusOK, pages{"0": page(2, 10, true), "10": page(1, 12, false)})
		r, rec := f.runner(t, f.cfg)
		must(t, r.sync(context.Background()))
		must(t, r.sync(context.Background()))
		assertLines(t, filepath.Join(f.dir, "yota"),
			"POST /adif/upload <QSO up to 10><EOR>",
			"POST /adif/upload <QSO up to 12><EOR>")
		assertLines(t, filepath.Join(f.dir, "requests"),
			"format=adif&per_page=5000&since_id=0",
			"format=adif&per_page=5000&since_id=10",
			"format=adif&per_page=5000&since_id=12")
		assertLines(t, f.cfg.statePath, "12")
		assertReport(t, rec, "pushed 3 QSOs to YOTA, Wavelog QSO id now at 12")
	})

	t.Run("a rejected upload keeps the cursor for a retry", func(t *testing.T) {
		f := newFakes(t, http.StatusInternalServerError, pages{"0": page(2, 10, true)})
		cfg := f.cfg
		cfg.stationID, cfg.qsoSince = "3,7", "2026-12-01"
		r, _ := f.runner(t, cfg)
		err := r.sync(context.Background())
		if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("want an error that names the HTTP status, got %v", err)
		}
		if _, err := os.Stat(cfg.statePath); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("the cursor must not be saved after a failed upload, stat says %v", err)
		}
		assertLines(t, filepath.Join(f.dir, "requests"), "format=adif&per_page=5000&qso_since=2026-12-01&since_id=0&station_id=3%2C7")
	})

	t.Run("an unreadable cursor stops before Wavelog is asked", func(t *testing.T) {
		f := newFakes(t, http.StatusOK, pages{"0": page(1, 12, false)})
		r, _ := f.runner(t, f.cfg)
		must(t, os.WriteFile(f.cfg.statePath, []byte("oops"), 0o600))
		err := r.sync(context.Background())
		if err == nil || !strings.Contains(err.Error(), f.cfg.statePath) {
			t.Fatalf("want an error that names the state file, got %v", err)
		}
		assertLines(t, filepath.Join(f.dir, "requests"))
	})

	t.Run("dry-run lists the QSOs and leaves YOTA and the state alone", func(t *testing.T) {
		f := newFakes(t, http.StatusOK, pages{"0": pageOf(2, 12, false, adifDoc)})
		cfg := f.cfg
		cfg.dryRun = true
		r, rec := f.runner(t, cfg)
		must(t, r.sync(context.Background()))
		assertLines(t, filepath.Join(f.dir, "yota"))
		if _, err := os.Stat(filepath.Dir(cfg.statePath)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a dry run must not create the state directory, stat says %v", err)
		}
		lines := splitLines(rec.String())
		if len(lines) != 4 || !strings.Contains(lines[0], "OPERATOR") ||
			lines[3] != "dry-run: 2 QSOs up to Wavelog QSO id 12 would be pushed; nothing was sent to YOTA" {
			t.Fatalf("unexpected report:\n%s", rec.String())
		}
		for i, want := range [][]string{
			{"2026-12-01", "174236", "DQ0YOTA", "N9EAT", "DL2XYZ", "20m", "FT8", "14.074", "EN42"},
			{"2026-12-02", "080000", "DK0XYZ", "W1AW", "40m", "PSK/PSK31", "7.074", "EM12"},
		} {
			for _, token := range want {
				if !strings.Contains(lines[i+1], token) {
					t.Errorf("listed QSO %d lacks %q: %q", i+1, token, lines[i+1])
				}
			}
		}
		// The cursor moved in memory, so the next dry run continues where this one ended.
		must(t, r.sync(context.Background()))
		assertLines(t, filepath.Join(f.dir, "requests"), "format=adif&per_page=5000&since_id=0", "format=adif&per_page=5000&since_id=12")
	})
}

func TestDaemon(t *testing.T) {
	// runAsDaemon runs a daemon that pushes every millisecond and is stopped after 40ms.
	runAsDaemon := func(t *testing.T, r *runner) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(40 * time.Millisecond); cancel() }()
		must(t, daemon(ctx, r, log.New(io.Discard, "", 0)))
	}

	t.Run("a failing push is retried until the daemon is stopped", func(t *testing.T) {
		f := newFakes(t, http.StatusInternalServerError, pages{"0": page(1, 12, false)})
		cfg := f.cfg
		cfg.every = time.Millisecond
		r, _ := f.runner(t, cfg)
		r.heartbeat = true
		runAsDaemon(t, r)
		if n := len(readLines(filepath.Join(f.dir, "yota"))); n < 2 {
			t.Fatalf("want the push retried until the daemon stops, got %d attempts", n)
		}
	})

	t.Run("a tick on which nothing happened is still reported", func(t *testing.T) {
		f := newFakes(t, http.StatusOK, pages{"0": page(2, 12, false)})
		cfg := f.cfg
		cfg.every, cfg.onAir = time.Millisecond, true
		r, rec := f.runner(t, cfg)
		r.heartbeat = true
		runAsDaemon(t, r)
		for _, want := range []string{
			"pushed 2 QSOs to YOTA, Wavelog QSO id now at 12",
			"no new QSOs, Wavelog QSO id 12",
			"on-air: clear (no radio known to Wavelog, no QSO in the log)",
			"on-air: nobody QRV, no radio known to Wavelog, no QSO in the log",
		} {
			if !strings.Contains(rec.String(), want) {
				t.Errorf("want %q in the daemon's report, got:\n%s", want, rec.String())
			}
		}
	})
}
