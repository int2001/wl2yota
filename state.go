package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// defaultStatePath is the cursor file in the user's config dir, for example
// ~/.config/wl2yota/last_id on Linux.
func defaultStatePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the config directory: %w", err)
	}
	return filepath.Join(dir, "wl2yota", "last_id"), nil
}

// cursor is the id of the newest Wavelog QSO that YOTA has accepted, kept in one
// file. A dry-run cursor lives in memory only, so a dry run leaves no trace.
type cursor struct {
	path  string
	dry   bool
	since int64 // the id this process last settled on
	known bool  // whether since was ever read or advanced
}

// initState makes sure the cursor's directory exists before anything is uploaded:
// a cursor that cannot be saved would re-upload the whole log on every run.
func initState(path string, dry bool) (*cursor, error) {
	if !dry {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("cannot create the directory for the state file %s: %w", path, err)
		}
	}
	return &cursor{path: path, dry: dry}, nil
}

// load returns the stored id, or 0 when there is no state file yet: the first run pushes everything.
func (c *cursor) load() (int64, error) {
	if c.dry && c.known {
		return c.since, nil
	}
	data, err := os.ReadFile(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		c.since, c.known = 0, true
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("cannot read the state file %s: %w", c.path, err)
	}
	id, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("the state file %s does not contain a QSO id but %q; fix it, or delete it to push the whole log again", c.path, snippet(data))
	}
	c.since, c.known = id, true
	return id, nil
}

// save stores id once YOTA accepted the page that ends with it.
func (c *cursor) save(id int64) error {
	c.since, c.known = id, true
	if c.dry {
		return nil
	}
	if err := os.WriteFile(c.path, []byte(strconv.FormatInt(id, 10)+"\n"), 0o600); err != nil {
		return fmt.Errorf("YOTA has the QSOs up to id %d, but the state file %s could not be updated; the next run uploads them again: %w", id, c.path, err)
	}
	return nil
}
