package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mmalinkina/order-intake/internal/intake"
)

func TestReadiness(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"database available", nil, http.StatusOK},
		{"database unavailable", errors.New("private connection detail"), http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			handler := New(nil, intake.DemoCatalog(), nil, func(ctx context.Context) error {
				called = true
				if _, ok := ctx.Deadline(); !ok {
					t.Error("the database check needs a deadline")
				}
				return tc.err
			})
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://10.0.0.3:8080/readyz", nil))
			if !called || recorder.Code != tc.status || strings.Contains(recorder.Body.String(), "private connection detail") {
				t.Fatalf("called=%v status=%d body=%q", called, recorder.Code, recorder.Body.String())
			}
			recorder = httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://10.0.0.3:8080/", nil))
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("the order UI must still require localhost, got %d", recorder.Code)
			}
		})
	}
}
