package main

import (
	"context"
	"log"
	"time"
)

// onAirEvery is how often the daemon refreshes the on-air state: a state counts as
// fresh for 5 minutes, so a minute keeps YOTA's view close to Wavelog's.
const onAirEvery = time.Minute

// refreshOnAir is updateOnAir for the current moment, in the shape both schedulers use.
func (r *runner) refreshOnAir(ctx context.Context) error { return r.updateOnAir(ctx, time.Now()) }

// once runs every job one time.
func once(ctx context.Context, r *runner) error {
	if err := r.sync(ctx); err != nil {
		return err
	}
	return r.refreshOnAir(ctx)
}

// daemon runs every job now and then on its own interval until ctx is cancelled.
// A job that fails is logged and tried again at its next interval; it never stops the daemon.
func daemon(ctx context.Context, r *runner, logger *log.Logger) error {
	logger.Printf("pushing every %s", r.cfg.every)
	syncs := time.NewTicker(r.cfg.every)
	defer syncs.Stop()
	var onAirs <-chan time.Time // nil, which never fires, unless -on-air is on
	if r.cfg.onAir {
		ticker := time.NewTicker(onAirEvery)
		defer ticker.Stop()
		onAirs = ticker.C
		logger.Printf("refreshing on-air every %s", onAirEvery)
	}
	attempt(ctx, logger, r.sync)
	for {
		attempt(ctx, logger, r.refreshOnAir)
		select {
		case <-ctx.Done():
			return nil
		case <-syncs.C:
			attempt(ctx, logger, r.sync)
		case <-onAirs:
		}
	}
}

// attempt runs a job and logs a failure. Being stopped during the job is no failure.
func attempt(ctx context.Context, logger *log.Logger, job func(context.Context) error) {
	if err := job(ctx); err != nil && ctx.Err() == nil {
		logger.Printf("%v; trying again at the next interval", err)
	}
}
