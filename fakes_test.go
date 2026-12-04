package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// emptyPage is Wavelog's export answer when there is nothing new.
const emptyPage = `{"data":{"exported":0,"lastfetchedid":0,"adif":null},"meta":{"has_more":false}}`

// pages is what the fake Wavelog answers to an export, by the since_id it was
// asked for. Any other since_id gets an empty page.
type pages map[string]string

// fakes is a Wavelog and a YOTA stand-in. Wavelog answers exports from pages, and
// serves the radios it finds in dir/radios.json and the newest QSO in dir/qso.json.
// YOTA answers every request with code. Both append what they receive to files in
// dir (requests, radios, yota), so a test can read it back without sharing memory
// with the handler goroutines.
type fakes struct {
	cfg config // points at the fakes, with a state file in dir
	dir string
}

func newFakes(t *testing.T, code int, exports pages) *fakes {
	dir := t.TempDir()
	log := func(name, line string) {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Error(err)
		}
	}
	wavelog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer wl2_test" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad token"}}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case qsoPath:
			log("requests", r.URL.RawQuery)
			if r.URL.Query().Get("format") != "adif" { // the on-air fallback asks for the newest QSO
				w.Write(fileOr(dir, "qso.json", `{"data":[]}`))
				return
			}
			answer, known := exports[r.URL.Query().Get("since_id")]
			if !known {
				answer = emptyPage
			}
			fmt.Fprint(w, answer)
		case radioList:
			log("radios", "listed")
			w.Write(fileOr(dir, "radios.json", `{"data":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	yota := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line := r.Method + " " + r.URL.Path
		if r.URL.Path == uploadPath {
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			body, _ := io.ReadAll(file)
			file.Close()
			line += " " + string(body)
		} else {
			body, _ := io.ReadAll(r.Body)
			if len(body) > 0 {
				line += " " + string(body)
			}
		}
		log("yota", line)
		w.WriteHeader(code)
	}))
	t.Cleanup(wavelog.Close)
	t.Cleanup(yota.Close)
	return &fakes{dir: dir, cfg: config{
		wavelogURL: wavelog.URL, wavelogToken: "wl2_test",
		yotaBase: yota.URL, yotaToken: "yota_test",
		statePath: filepath.Join(dir, "state", "last_id"),
	}}
}

// runner wires a runner to the fakes for the given settings and hands it back
// together with everything it reports.
func (f *fakes) runner(t *testing.T, cfg config) (*runner, *recorder) {
	t.Helper()
	cur, err := initState(f.cfg.statePath, cfg.dryRun)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	client := newClient()
	return &runner{
		cfg:     cfg,
		wavelog: api{f.cfg.wavelogURL, f.cfg.wavelogToken, client},
		yota:    api{f.cfg.yotaBase, f.cfg.yotaToken, client},
		cur:     cur,
		report:  rec.printf,
	}, rec
}

// recorder collects what a runner reports.
type recorder struct{ strings.Builder }

func (rec *recorder) printf(format string, args ...any) {
	fmt.Fprintf(&rec.Builder, format+"\n", args...)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// assertLines fails unless the file holds exactly these lines.
func assertLines(t *testing.T, path string, want ...string) {
	t.Helper()
	if got := readLines(path); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", path, got, want)
	}
}

// assertReport fails unless the runner reported exactly these lines.
func assertReport(t *testing.T, rec *recorder, want ...string) {
	t.Helper()
	if got := splitLines(rec.String()); !slices.Equal(got, want) {
		t.Errorf("reported:\n got %q\nwant %q", got, want)
	}
}

// fileOr is a canned answer kept in dir, or the fallback when the test wrote none.
func fileOr(dir, name, fallback string) []byte {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return []byte(fallback)
	}
	return data
}

// splitLines returns the lines of a text in which every line ends with a newline.
func splitLines(text string) []string {
	lines := strings.Split(text, "\n")
	return lines[:len(lines)-1]
}

// readLines returns the lines of a file; a missing file gives none.
func readLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return splitLines(string(data))
}
