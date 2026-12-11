package intake

import (
	"context"
	"errors"
	"time"
)

type Status string

const (
	Queued     Status = "queued"
	Processing Status = "processing"
	Ready      Status = "ready"
	Approved   Status = "approved"
	Failed     Status = "failed"
)

var (
	ErrLeaseLost = errors.New("job lease was lost")
	ErrConflict  = errors.New("only a draft awaiting review can be approved")
	ErrNotFound  = errors.New("order not found")
)

type Job struct {
	ID      int64
	Attempt int
	PDF     []byte
}

type Order struct {
	ID            int64
	Filename      string
	Status        Status
	Attempt       int
	CreatedAt     time.Time
	LastError     string
	Lines         []Line
	ApprovedLines []ApprovedLine
}

type Queue interface {
	ReserveModelCall(context.Context, Job, int64, int64) (bool, error)
	CompleteForReview(context.Context, Job, []Line, string) error
	Claim(context.Context, time.Duration) (*Job, error)
	Complete(context.Context, Job, []Line) error
	Fail(context.Context, Job, string, bool) error
}
