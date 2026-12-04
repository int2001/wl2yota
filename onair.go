package main

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// onAirMaxAge is how old a radio's state may be for the club to count as on air.
const onAirMaxAge = 5 * time.Minute

// qrvMemory is what this process last made YOTA show about being on air, so YOTA
// is only called when that would change. It lives in memory: a dry run leaves no
// trace, and a process that starts while the club is already QRT still clears up once.
type qrvMemory struct {
	shown   onAir // what was published last
	onAir   bool  // whether YOTA currently shows the club as on air
	settled bool  // whether this process established YOTA's state at least once
}

// updateOnAir publishes the club's newest radio as on-air while its state is younger
// than 5 minutes, and withdraws it once it is not. Nothing happens without -on-air;
// a dry run only prints the decision.
func (r *runner) updateOnAir(ctx context.Context, now time.Time) error {
	if !r.cfg.onAir {
		return nil
	}
	radios, err := r.wavelog.radios(ctx)
	if err != nil {
		return err
	}

	// ponytail: one on-air slot, so only the newest radio speaks for the club and a
	// satellite is published with its TX frequency, the uplink. Publish every fresh
	// radio and the downlink for satellites if YOTA and the club need that.
	var newest radio
	var seen time.Time
	for _, rd := range radios {
		if rd.UpdatedAt == "" {
			continue // never reported a state, so it cannot be the freshest
		}
		at, err := time.ParseInLocation(time.DateTime, rd.UpdatedAt, time.UTC)
		if err != nil {
			return fmt.Errorf("Wavelog radio %q reports updated_at %q, which is not a UTC time I can read", rd.Radio, rd.UpdatedAt)
		}
		if at.After(seen) {
			newest, seen = rd, at
		}
	}

	var want onAir // zero means the club is not on air
	fresh := !seen.IsZero() && now.Sub(seen) < onAirMaxAge
	if fresh && newest.Mode != "" {
		want = onAir{mhz(newest.Frequency), newest.Mode}
	}
	on := want != onAir{}
	state := "no radio known to Wavelog"
	if !seen.IsZero() {
		state = fmt.Sprintf("radio %s updated %s ago", newest.Radio, now.Sub(seen).Round(time.Second))
		if fresh && newest.Mode == "" {
			state = "newest radio " + newest.Radio + " sent no mode"
		}
	}
	if r.qrv.settled && r.qrv.onAir == on && (!on || r.qrv.shown == want) {
		if on {
			r.idle("on-air: still QRV, %s MHz %s (%s)", r.qrv.shown.Frequency, r.qrv.shown.Mode, state)
		} else {
			r.idle("on-air: nobody QRV, %s", state)
		}
		return nil // YOTA already shows exactly this
	}

	what := "clear (" + state + ")"
	if on {
		what = fmt.Sprintf("set %s MHz %s (%s)", want.Frequency, want.Mode, state)
	}
	if r.cfg.dryRun {
		r.report("dry-run: on-air: would %s", what)
	} else {
		if on {
			err = r.yota.setOnAir(ctx, want)
		} else {
			err = r.yota.clearOnAir(ctx)
		}
		if err != nil {
			return fmt.Errorf("telling YOTA to %s failed: %w", what, err)
		}
		r.report("on-air: %s", what)
	}
	r.qrv = qrvMemory{shown: want, onAir: on, settled: true}
	return nil
}

// mhz formats a frequency in Hz the way YOTA expects it, e.g. 14205500 as 14.2055.
func mhz(hz int64) string { return strconv.FormatFloat(float64(hz)/1e6, 'f', -1, 64) }
