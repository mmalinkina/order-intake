package postgres

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mmalinkina/order-intake/internal/intake"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	ctx := t.Context()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("intake_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := &Store{Pool: pool}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestConcurrentUploadsShareOneJob(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	var requests sync.WaitGroup
	var ids [12]int64
	var errs [12]error
	for i := range ids {
		requests.Add(1)
		go func() {
			defer requests.Done()
			ids[i], errs[i] = store.Enqueue(ctx, "purchase.pdf", []byte("same PDF"))
		}()
	}
	requests.Wait()

	for i := range ids {
		if errs[i] != nil || ids[i] == 0 || ids[i] != ids[0] {
			t.Fatalf("upload %d got id=%d, error=%v; first id=%d", i, ids[i], errs[i], ids[0])
		}
	}
	job, err := store.Claim(ctx, time.Minute)
	if err != nil || job == nil || job.ID != ids[0] {
		t.Fatalf("claim = %+v, %v", job, err)
	}
	job, err = store.Claim(ctx, time.Minute)
	if err != nil || job != nil {
		t.Fatalf("claimed an extra job: %+v, %v", job, err)
	}
}

func TestExpiredWorkerCannotReplaceRecoveredDraft(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	id, err := store.Enqueue(ctx, "recovery.pdf", []byte("PDF"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Claim(ctx, time.Minute)
	if err != nil || first == nil {
		t.Fatalf("first claim = %+v, %v", first, err)
	}

	if _, err := store.Pool.Exec(ctx, "UPDATE orders SET lease_until = now() - interval '1 second' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	second, err := store.Claim(ctx, time.Minute)
	if err != nil || second == nil || second.ID != id || second.Attempt != first.Attempt+1 {
		t.Fatalf("recovered claim = %+v, %v", second, err)
	}
	lines := []intake.Line{{Page: 1, Source: "Washer M8 - 7 pcs", Item: "Washer M8", Quantity: 7, Unit: "pcs"}}
	if err := store.Complete(ctx, *second, lines); err != nil {
		t.Fatal(err)
	}
	if err := store.Complete(ctx, *first, nil); err != intake.ErrLeaseLost {
		t.Fatalf("expired worker error = %v; want lost lease", err)
	}
	got, err := store.Get(ctx, id)
	if err != nil || got.Status != intake.Ready || len(got.Lines) != 1 || got.Lines[0].Quantity != 7 {
		t.Fatalf("stored draft = %+v, %v", got, err)
	}
}

func TestDraftCanBeApprovedOnce(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	id, err := store.Enqueue(ctx, "approve.pdf", []byte("PDF"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.Claim(ctx, time.Minute)
	if err != nil || job == nil {
		t.Fatalf("claim = %+v, %v", job, err)
	}
	if err := store.Complete(ctx, *job, []intake.Line{{Quantity: 3}}); err != nil {
		t.Fatal(err)
	}
	approved := []intake.ApprovedLine{{Decision: intake.Decision{SKU: "WASHER-M8-ZN", Quantity: 3, Unit: "ea"}, TotalPieces: 3}}
	if err := store.Approve(ctx, id, approved); err != nil {
		t.Fatal(err)
	}
	if err := store.Approve(ctx, id, nil); err != intake.ErrConflict {
		t.Fatalf("repeat approval error = %v; want conflict", err)
	}
	got, err := store.Get(ctx, id)
	if err != nil || got.Status != intake.Approved || len(got.ApprovedLines) != 1 || got.ApprovedLines[0].SKU != "WASHER-M8-ZN" {
		t.Fatalf("approved draft = %+v, %v", got, err)
	}
}

func TestWorkerSavesDraftFromPDF(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	pdf, err := os.ReadFile("../../demo/purchase-order.pdf")
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Enqueue(ctx, "purchase-order.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	worker := intake.Worker{Queue: store, Extractor: intake.Rules{}, Timeout: time.Second}
	worked, err := worker.ProcessOne(ctx)
	if err != nil || !worked {
		t.Fatalf("process job: worked=%v err=%v", worked, err)
	}
	order, err := store.Get(ctx, id)
	if err != nil || order.Status != intake.Ready || len(order.Lines) != 4 {
		t.Fatalf("expected a ready draft with 4 lines, got %+v, err=%v", order, err)
	}
}
