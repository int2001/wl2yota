package main

import (
	"context"
	"fmt"
)

// runner holds everything that lives as long as the process: the settings, both
// APIs, the QSO cursor and what was last told to YOTA about being on air.
type runner struct {
	cfg           config
	wavelog, yota api
	cur           *cursor
	qrv           qrvMemory
	report        func(format string, args ...any) // gets one line per call
	heartbeat     bool                             // also report a tick on which nothing happened
}

// sync uploads every QSO above the cursor to YOTA, one page at a time, and moves
// the cursor forward only once YOTA accepted a page. A page that fails is left for
// the next run; YOTA drops the QSOs it already has. In a dry run the QSOs are
// listed instead, and the cursor moves in memory only.
func (r *runner) sync(ctx context.Context) error {
	since, err := r.cur.load()
	if err != nil {
		return err
	}
	pushed := 0
	for {
		page, err := r.wavelog.fetchADIF(ctx, since, r.cfg.stationID, r.cfg.qsoSince)
		if err != nil {
			return err
		}
		if page.Exported == 0 {
			break
		}
		if page.LastFetchedID <= since || page.ADIF == "" {
			return fmt.Errorf("Wavelog reports %d QSOs but gives no usable page (last id %d, cursor %d); stopping instead of looping or uploading an empty file", page.Exported, page.LastFetchedID, since)
		}
		if r.cfg.dryRun {
			if pushed == 0 { // the header belongs to the first listed page only
				r.report(qsoLine, "QSO_DATE", "TIME", "STATION", "CALL", "OPERATOR", "BAND", "MODE", "FREQ", "GRID")
			}
			listQSOs(r.report, page.ADIF)
		} else if err := r.yota.uploadADIF(ctx, page.ADIF, fmt.Sprintf("wavelog-%d.adi", page.LastFetchedID)); err != nil {
			return fmt.Errorf("the QSOs up to id %d were not uploaded; the cursor stays at %d and the next run tries again: %w", page.LastFetchedID, since, err)
		}
		if err := r.cur.save(page.LastFetchedID); err != nil {
			return err
		}
		pushed, since = pushed+page.Exported, page.LastFetchedID
		if !page.HasMore {
			break
		}
	}
	switch {
	case r.cfg.dryRun:
		r.report("dry-run: %d QSOs up to Wavelog QSO id %d would be pushed; nothing was sent to YOTA", pushed, since)
	case pushed > 0:
		r.report("pushed %d QSOs to YOTA, Wavelog QSO id now at %d", pushed, since)
	default:
		r.idle("no new QSOs, Wavelog QSO id %d", since)
	}
	return nil
}

// idle reports a tick on which nothing happened. Only a daemon hears it: it would
// otherwise look dead. A single run stays silent, so that cron has nothing to mail.
func (r *runner) idle(format string, args ...any) {
	if r.heartbeat {
		r.report(format, args...)
	}
}
