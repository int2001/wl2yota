// Command wl2yota pushes newly logged Wavelog QSOs to a YOTA event station and can
// publish the station's newest radio as on-air (QRV).
//
// Run it once, by hand or from cron, or keep it running with -every. Settings come
// from flags or the same-named environment variables; -h lists them. The id of the
// newest pushed QSO is kept in a state file, so the first run uploads the whole log
// and later runs only what is new. -dry-run shows what would be sent.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// stationSlug is a YOTA station as it appears in the API URL, for example dq0yota.
var stationSlug = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// config is everything a run needs.
type config struct {
	wavelogURL, wavelogToken string
	yotaBase, yotaToken      string
	yotaStation              string // the station's slug in the YOTA API
	stationID, qsoSince      string // optional filters, applied by Wavelog
	statePath                string
	every                    time.Duration // > 0: keep running and push every interval
	dryRun                   bool          // print what would be sent instead of sending it
	onAir                    bool          // also keep YOTA's on-air state current
}

// setting is one required value and where the user can supply it.
type setting struct{ flag, env, value string }

func main() {
	if err := cli(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "wl2yota:", err)
		os.Exit(1)
	}
}

// cli parses the command line and runs the jobs once or, with -every, until stopped.
func cli(args []string, stdout io.Writer) error {
	cfg, err := parseFlags(args)
	if err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}

	// Ctrl-C or a plain kill ends a daemon cleanly; the step in flight is cancelled.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cur, err := initState(cfg.statePath, cfg.dryRun)
	if err != nil {
		return err
	}
	client := newClient()
	r := &runner{
		cfg:     cfg,
		wavelog: api{cfg.wavelogURL, cfg.wavelogToken, client},
		yota:    api{cfg.yotaBase, cfg.yotaToken, client},
		cur:     cur,
	}
	if cfg.every > 0 {
		logger := log.New(os.Stderr, "", log.LstdFlags)
		r.report, r.heartbeat = logger.Printf, true
		return daemon(ctx, r, logger)
	}
	r.report = func(format string, args ...any) { fmt.Fprintf(stdout, format+"\n", args...) }
	return once(ctx, r)
}

// parseFlags reads the flags; the connection settings fall back to same-named env vars.
func parseFlags(args []string) (config, error) {
	var c config
	fs := flag.NewFlagSet("wl2yota", flag.ExitOnError)
	fs.StringVar(&c.wavelogURL, "wavelog-url", os.Getenv("WAVELOG_URL"), "Wavelog base URL, e.g. https://log.example.com (env WAVELOG_URL)")
	fs.StringVar(&c.wavelogToken, "wavelog-token", os.Getenv("WAVELOG_TOKEN"), "Wavelog API v2 token, wl2_... with scope qso:read, plus radio:read for -on-air (env WAVELOG_TOKEN)")
	fs.StringVar(&c.yotaToken, "yota-token", os.Getenv("YOTA_TOKEN"), "YOTA API token (env YOTA_TOKEN)")
	fs.StringVar(&c.yotaStation, "yota-station", envOr("YOTA_STATION", "dq0yota"), "your YOTA station, the slug at the end of its API URL (env YOTA_STATION)")
	fs.StringVar(&c.stationID, "station-id", os.Getenv("STATION_ID"), "comma-separated Wavelog station location ids, empty means all (env STATION_ID)")
	fs.StringVar(&c.qsoSince, "qso-since", "", "only QSOs logged on or after this date, YYYY-MM-DD")
	fs.StringVar(&c.statePath, "state", "", "file that holds the id of the newest pushed QSO (default: wl2yota/last_id in your user config dir)")
	fs.DurationVar(&c.every, "every", 0, "keep running and push every interval, e.g. 15m")
	fs.BoolVar(&c.dryRun, "dry-run", false, "print what would be sent to YOTA instead of sending it; writes no state file")
	fs.BoolVar(&c.onAir, "on-air", false, "also publish the station as on-air while the newest radio state, or the newest QSO, is younger than 5m")
	fs.Parse(args) // exits by itself on a bad flag or -h

	c.wavelogURL, c.yotaBase = strings.TrimRight(c.wavelogURL, "/"), yotaBaseURL(c.yotaStation)
	if c.statePath == "" {
		path, err := defaultStatePath()
		if err != nil {
			return c, fmt.Errorf("--state not given and %w", err)
		}
		c.statePath = path
	}
	return c, nil
}

// validate rejects a configuration that cannot work, naming everything that is wrong at once.
func (c config) validate() error {
	required := []setting{
		{"-wavelog-url", "WAVELOG_URL", c.wavelogURL},
		{"-wavelog-token", "WAVELOG_TOKEN", c.wavelogToken},
	}
	if !c.dryRun { // a dry run never talks to YOTA
		required = append(required, setting{"-yota-token", "YOTA_TOKEN", c.yotaToken})
	}
	var missing []string
	for _, s := range required {
		if s.value == "" {
			missing = append(missing, s.flag+" (or env "+s.env+")")
		}
	}
	if len(missing) > 0 {
		hint := "run with -h for help"
		if _, err := os.Stat(".env"); err == nil {
			hint = "there is a .env in this directory, but I do not read it; export it first: set -a; source .env; set +a"
		}
		return fmt.Errorf("missing settings: %s; %s", strings.Join(missing, ", "), hint)
	}
	u, err := url.Parse(c.wavelogURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("--wavelog-url %q is not an absolute http(s) URL such as https://log.example.com", c.wavelogURL)
	}
	if !stationSlug.MatchString(c.yotaStation) {
		return fmt.Errorf("--yota-station %q is not a station slug such as dq0yota; it is the last part of your station's YOTA API URL", c.yotaStation)
	}
	if c.every != 0 && c.every < time.Minute {
		return fmt.Errorf("--every %s is too short; use at least 1m so the APIs are not hammered", c.every)
	}
	return nil
}

// envOr returns the environment variable, or fallback when it is empty or unset.
func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
