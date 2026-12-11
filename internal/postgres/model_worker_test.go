package postgres

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mmalinkina/order-intake/internal/intake"
)

func TestModelTimeoutProducesDraftAndKeepsReservation(t *testing.T) {
	store := testStore(t)
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		time.Sleep(600 * time.Millisecond)
		w.WriteHeader(http.StatusGatewayTimeout)
	}))
	defer model.Close()
	pdf, err := os.ReadFile("../../demo/purchase-order.pdf")
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Enqueue(t.Context(), "order.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	worker := intake.Worker{
		Queue:     store,
		Extractor: intake.Ollama{Client: model.Client(), BaseURL: model.URL, Model: "test"},
		Timeout:   3 * time.Second,
		Model:     &intake.ModelLimits{BudgetMicros: 500, CallCostMicros: 500, Timeout: 250 * time.Millisecond},
	}
	worked, err := worker.ProcessOne(t.Context())
	if !worked || err != nil {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	draft, err := store.Get(t.Context(), id)
	if err != nil || draft.Status != intake.Ready || len(draft.Lines) != 4 ||
		!strings.Contains(draft.LastError, "timed out") || draft.Attempt != 1 || calls.Load() != 1 {
		t.Fatalf("draft=%+v calls=%d err=%v", draft, calls.Load(), err)
	}
	var reserved int64
	if err := store.Pool.QueryRow(t.Context(), "SELECT model_reserved_micros FROM orders WHERE id = $1", id).Scan(&reserved); err != nil || reserved != 500 {
		t.Fatalf("reserved=%d err=%v", reserved, err)
	}
}

func TestModelOverBudgetIsNotCalled(t *testing.T) {
	store := testStore(t)
	pdf, err := os.ReadFile("../../demo/purchase-order.pdf")
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Enqueue(t.Context(), "order.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	worker := intake.Worker{
		Queue: store, Timeout: time.Second, Extractor: unexpectedModel{t},
		Model: &intake.ModelLimits{BudgetMicros: 499, CallCostMicros: 500, Timeout: 100 * time.Millisecond},
	}
	worked, err := worker.ProcessOne(t.Context())
	if !worked || err != nil {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	draft, err := store.Get(t.Context(), id)
	if err != nil || draft.Status != intake.Ready || !strings.Contains(draft.LastError, "budget") {
		t.Fatalf("draft=%+v err=%v", draft, err)
	}
}

type unexpectedModel struct{ t *testing.T }

func (m unexpectedModel) Extract(context.Context, []string) ([]intake.Line, error) {
	m.t.Fatal("model called above budget")
	return nil, nil
}

func TestModelBudgetPersistsAcrossRecoveredAttempts(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	id, err := store.Enqueue(ctx, "order.pdf", []byte("order"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Claim(ctx, time.Minute)
	if err != nil || first == nil {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	if ok, err := store.ReserveModelCall(ctx, *first, 500, 300); !ok || err != nil {
		t.Fatalf("first reservation: ok=%v err=%v", ok, err)
	}
	if ok, err := store.ReserveModelCall(ctx, *first, 500, 100); ok || err != nil {
		t.Fatalf("duplicate reservation: ok=%v err=%v", ok, err)
	}
	if _, err := store.Pool.Exec(ctx, "UPDATE orders SET lease_until = now() - interval '1 second' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	next, err := store.Claim(ctx, time.Minute)
	if err != nil || next == nil || next.Attempt != 2 {
		t.Fatalf("next=%+v err=%v", next, err)
	}
	if ok, err := store.ReserveModelCall(ctx, *next, 500, 300); ok || err != nil {
		t.Fatalf("retry above budget: ok=%v err=%v", ok, err)
	}
	if ok, err := store.ReserveModelCall(ctx, *next, 500, 200); !ok || err != nil {
		t.Fatalf("retry at exact budget: ok=%v err=%v", ok, err)
	}
}
