package main

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// onAirMaxAge is how old evidence may be for the station to count as on air.
const onAirMaxAge = 5 * time.Minute

// qrvMemory is what this process last made YOTA show about being on air, so YOTA
// is only called when that would change. It lives in memory: a dry run leaves no
// trace, and a process that starts while the station is already QRT still clears up once.
type qrvMemory struct {
	shown   onAir // what was published last
	onAir   bool  // whether YOTA currently shows the station as on air
	settled bool  // whether this process established YOTA's state at least once
}

// updateOnAir keeps YOTA's on-air entry true to what Wavelog knows. The station counts
// as on air while its newest radio state is younger than 5 minutes. Is that older, or
// without a mode, the newest QSO counts while it ended no more than 5 minutes ago, so
// a station that logs normally is QRV without CAT. Nothing happens without -on-air;
// a dry run only prints the decision.
func (r *runner) updateOnAir(ctx context.Context, now time.Time) error {
	if !r.cfg.onAir {
		return nil
	}
	radios, err := r.wavelog.radios(ctx)
	if err != nil {
		return err
	}

	// ponytail: one on-air slot, so only the newest radio speaks for the station and a
	// satellite is published with its TX frequency, the uplink. Publish every fresh
	// radio and the downlink for satellites if YOTA and the club need that.
	newest, seen, err := newestRadio(radios)
	if err != nil {
		return err
	}
	fresh := !seen.IsZero() && now.Sub(seen) < onAirMaxAge
	radioState := "no radio known to Wavelog"
	if !seen.IsZero() {
		radioState = fmt.Sprintf("radio %s updated %s ago", newest.Radio, now.Sub(seen).Round(time.Second))
		if fresh && newest.Mode == "" {
			radioState = "newest radio " + newest.Radio + " sent no mode"
		}
	}

	var want onAir      // zero means the station is not on air
	var evidence string // what says the station is on air
	var silence string  // what says it is not
	if fresh && newest.Mode != "" {
		want, evidence = onAir{mhz(newest.Frequency), newest.Mode}, radioState
	} else {
		q, err := r.wavelog.newestQSO(ctx, r.cfg.stationID)
		if err != nil {
			return err
		}
		qsoState := "no QSO in the log"
		if heard := q.lastHeard(); !heard.IsZero() {
			qsoState = fmt.Sprintf("last QSO with %s %s ago", q.Call, now.Sub(heard).Round(time.Second))
			if now.Sub(heard) < onAirMaxAge && q.mode() != "" && q.Frequency > 0 {
				want, evidence = onAir{mhz(q.Frequency), q.mode()}, qsoState
			}
		}
		if evidence == "" {
			silence = radioState + ", " + qsoState
		}
	}

	on := want != onAir{}
	if r.qrv.settled && r.qrv.onAir == on && (!on || r.qrv.shown == want) {
		if on {
			r.idle("on-air: still QRV, %s MHz %s (%s)", r.qrv.shown.Frequency, r.qrv.shown.Mode, evidence)
		} else {
			r.idle("on-air: nobody QRV, %s", silence)
		}
		return nil // YOTA already shows exactly this
	}
	what := "clear (" + silence + ")"
	if on {
		what = fmt.Sprintf("set %s MHz %s (%s)", want.Frequency, want.Mode, evidence)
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

// newestRadio picks the radio with the freshest state and the moment of that state.
func newestRadio(radios []radio) (radio, time.Time, error) {
	var newest radio
	var seen time.Time
	for _, rd := range radios {
		if rd.UpdatedAt == "" {
			continue // never reported a state, so it cannot be the freshest
		}
		at, err := time.ParseInLocation(time.DateTime, rd.UpdatedAt, time.UTC)
		if err != nil {
			return newest, seen, fmt.Errorf("Wavelog radio %q reports updated_at %q, which is not a UTC time I can read", rd.Radio, rd.UpdatedAt)
		}
		if at.After(seen) {
			newest, seen = rd, at
		}
	}
	return newest, seen, nil
}

// mhz formats a frequency in Hz the way YOTA expects it, e.g. 14205500 as 14.2055.
func mhz(hz int64) string { return strconv.FormatFloat(float64(hz)/1e6, 'f', -1, 64) }
