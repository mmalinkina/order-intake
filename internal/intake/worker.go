package intake

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mmalinkina/order-intake/internal/routing"
)

type ModelLimits struct {
	BudgetMicros   int64
	CallCostMicros int64
	Timeout        time.Duration
}

type Worker struct {
	Model     *ModelLimits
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

	if w.Model != nil {
		return true, w.processModel(ctx, runCtx, *job, pages)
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

func (w Worker) processModel(ctx, runCtx context.Context, job Job, pages []string) error {
	limits := w.Model
	deadline, _ := runCtx.Deadline()
	decision := routing.Decide(routing.Input{
		BudgetMicros:  limits.BudgetMicros,
		TimeRemaining: time.Until(deadline),
		Model:         &routing.ModelQuote{MaxCostMicros: limits.CallCostMicros, RequiredTime: limits.Timeout},
	})
	switch decision.Reason {
	case routing.InsufficientBudget:
		return w.fallback(ctx, job, pages, "Model budget exceeded")
	case routing.InsufficientTime:
		return w.fallback(ctx, job, pages, "Not enough time to call the model")
	case routing.NoUsableQuote:
		return w.fallback(ctx, job, pages, "Model limits are invalid")
	}

	reserved, err := w.Queue.ReserveModelCall(runCtx, job, limits.BudgetMicros, limits.CallCostMicros)
	if err != nil {
		return err
	}
	if !reserved {
		return w.fallback(ctx, job, pages, "Model budget unavailable")
	}
	if time.Until(deadline) < limits.Timeout {
		return w.fallback(ctx, job, pages, "Not enough time to call the model")
	}

	modelCtx, cancel := context.WithTimeout(runCtx, limits.Timeout)
	defer cancel()
	lines, err := w.Extractor.Extract(modelCtx, pages)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(modelCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return w.fallback(ctx, job, pages, "Model timed out")
	}
	if err != nil {
		return w.Queue.Fail(ctx, job, err.Error(), !errors.Is(err, ErrNoLines))
	}
	return w.Queue.Complete(ctx, job, lines)
}

func (w Worker) fallback(ctx context.Context, job Job, pages []string, reason string) error {
	lines, err := (Rules{}).Extract(ctx, pages)
	if err != nil {
		return w.Queue.Fail(ctx, job, reason+" · no draft could be prepared from the PDF", false)
	}
	return w.Queue.CompleteForReview(ctx, job, lines, reason+" · review the draft against the original PDF")
}
