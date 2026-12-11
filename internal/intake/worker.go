package intake

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

type Worker struct {
	Queue     Queue
	Extractor Extractor
	Logger    *slog.Logger
	Timeout   time.Duration
}

func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()

	for ctx.Err() == nil {
		worked, err := w.ProcessOne(ctx)
		if err != nil && ctx.Err() == nil {
			w.Logger.Error("worker iteration failed", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w Worker) ProcessOne(ctx context.Context) (bool, error) {
	job, err := w.Queue.Claim(ctx, w.Timeout+15*time.Second)
	if err != nil || job == nil {
		return false, err
	}

	runCtx, cancel := context.WithTimeout(ctx, w.Timeout)
	defer cancel()
	pages, err := ReadPDF(runCtx, job.PDF)
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if err != nil {
		return true, w.Queue.Fail(ctx, *job, err.Error(), errors.Is(err, context.DeadlineExceeded))
	}

	lines, err := w.Extractor.Extract(runCtx, pages)
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if err != nil {
		return true, w.Queue.Fail(ctx, *job, err.Error(), !errors.Is(err, ErrNoLines))
	}

	return true, w.Queue.Complete(ctx, *job, lines)
}
