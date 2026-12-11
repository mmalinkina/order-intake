package postgres

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mmalinkina/order-intake/internal/intake"
)

type Store struct {
	Pool *pgxpool.Pool
}

func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1280030037)"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, schema); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) Enqueue(ctx context.Context, filename string, pdf []byte) (int64, error) {
	digest := sha256.Sum256(pdf)
	var id int64
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO orders (digest, filename, pdf) VALUES ($1, $2, $3)
		ON CONFLICT (digest) DO NOTHING
		RETURNING id
	`, digest[:], filename, pdf).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.Pool.QueryRow(ctx, "SELECT id FROM orders WHERE digest = $1", digest[:]).Scan(&id)
	}
	return id, err
}

func (s *Store) Claim(ctx context.Context, duration time.Duration) (*intake.Job, error) {
	if duration <= 0 {
		return nil, fmt.Errorf("lease duration must be positive")
	}
	if _, err := s.Pool.Exec(ctx, `
		WITH expired AS (
			SELECT id FROM orders
			WHERE status = 'processing' AND lease_until <= statement_timestamp() AND attempts = 3
			FOR UPDATE SKIP LOCKED
		)
		UPDATE orders SET status = 'failed', lease_until = NULL,
			last_error = 'Worker stopped before completing the final attempt.'
		FROM expired WHERE orders.id = expired.id
	`); err != nil {
		return nil, err
	}
	var job intake.Job
	err := s.Pool.QueryRow(ctx, `
		WITH next AS (
			SELECT id
			FROM orders
			WHERE attempts < 3 AND (
				(status = 'queued' AND run_after <= statement_timestamp()) OR
				(status = 'processing' AND lease_until <= statement_timestamp())
			)
			ORDER BY COALESCE(lease_until, run_after), id
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE orders
		SET status = 'processing', attempts = attempts + 1,
			lease_until = statement_timestamp() + $1::bigint * interval '1 microsecond',
			last_error = ''
		FROM next WHERE orders.id = next.id
		RETURNING orders.id, orders.attempts, orders.pdf
	`, duration.Microseconds()).Scan(&job.ID, &job.Attempt, &job.PDF)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (s *Store) ReserveModelCall(ctx context.Context, job intake.Job, budget, cost int64) (bool, error) {
	if cost < 0 || budget < cost {
		return false, nil
	}
	tag, err := s.Pool.Exec(ctx, `
  UPDATE orders
  SET model_reserved_micros = model_reserved_micros + $3,
      model_reserved_attempt = $2
  WHERE id = $1 AND attempts = $2 AND status = 'processing'
    AND lease_until > statement_timestamp() AND model_reserved_attempt < $2
    AND model_reserved_micros <= $4::bigint - $3::bigint
 `, job.ID, job.Attempt, cost, budget)
	return tag.RowsAffected() == 1, err
}

func (s *Store) Complete(ctx context.Context, job intake.Job, lines []intake.Line) error {
	return s.CompleteForReview(ctx, job, lines, "")
}

func (s *Store) CompleteForReview(ctx context.Context, job intake.Job, lines []intake.Line, warning string) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE orders SET status = 'ready', lines = $3, lease_until = NULL, last_error = $4
		WHERE id = $1 AND attempts = $2 AND status = 'processing'
			AND lease_until > statement_timestamp()
	`, job.ID, job.Attempt, lines, warning)
	if err == nil && tag.RowsAffected() == 0 {
		return intake.ErrLeaseLost
	}
	return err
}

func (s *Store) Fail(ctx context.Context, job intake.Job, reason string, retry bool) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE orders SET
			status = CASE WHEN $4 AND attempts < 3 THEN 'queued' ELSE 'failed' END,
			run_after = statement_timestamp() + attempts * interval '2 seconds',
			lease_until = NULL, last_error = $3
		WHERE id = $1 AND attempts = $2 AND status = 'processing'
			AND lease_until > statement_timestamp()
	`, job.ID, job.Attempt, reason, retry)
	if err == nil && tag.RowsAffected() == 0 {
		return intake.ErrLeaseLost
	}
	return err
}

func (s *Store) Get(ctx context.Context, id int64) (intake.Order, error) {
	var order intake.Order
	err := s.Pool.QueryRow(ctx, `
		SELECT id, filename, status, attempts, created_at, last_error, lines, approved_lines
		FROM orders WHERE id = $1
	`, id).Scan(&order.ID, &order.Filename, &order.Status, &order.Attempt, &order.CreatedAt,
		&order.LastError, &order.Lines, &order.ApprovedLines)
	if errors.Is(err, pgx.ErrNoRows) {
		return order, intake.ErrNotFound
	}
	return order, err
}

func (s *Store) List(ctx context.Context) ([]intake.Order, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, filename, status, attempts, created_at
		FROM orders ORDER BY id DESC LIMIT 50
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orders []intake.Order
	for rows.Next() {
		var order intake.Order
		if err := rows.Scan(&order.ID, &order.Filename, &order.Status, &order.Attempt, &order.CreatedAt); err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

func (s *Store) Original(ctx context.Context, id int64) (string, []byte, error) {
	var filename string
	var pdf []byte
	err := s.Pool.QueryRow(ctx, "SELECT filename, pdf FROM orders WHERE id = $1", id).Scan(&filename, &pdf)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, intake.ErrNotFound
	}
	return filename, pdf, err
}

func (s *Store) Approve(ctx context.Context, id int64, lines []intake.ApprovedLine) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE orders SET status = 'approved', approved_lines = $2, approved_at = statement_timestamp()
		WHERE id = $1 AND status = 'ready'
	`, id, lines)
	if err == nil && tag.RowsAffected() == 0 {
		return intake.ErrConflict
	}
	return err
}
