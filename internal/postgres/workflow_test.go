package postgres

import (
	"bytes"
	"encoding/csv"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mmalinkina/order-intake/internal/intake"
	"github.com/mmalinkina/order-intake/internal/web"
)

func TestPDFUploadReviewAndCSVExport(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	pdf, err := os.ReadFile("../../demo/purchase-order.pdf")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := web.New(store, intake.DemoCatalog(), logger, store.Pool.Ping)
	upload := func() string {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		file, err := writer.CreateFormFile("pdf", "purchase-order.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(pdf); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost/orders", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusSeeOther {
			t.Fatalf("upload: %d %q", response.Code, response.Body.String())
		}
		return response.Header().Get("Location")
	}

	path := upload()
	if duplicate := upload(); duplicate != path {
		t.Fatalf("duplicate was redirected to %q instead of %q", duplicate, path)
	}
	worker := intake.Worker{Queue: store, Extractor: intake.Rules{}, Logger: logger, Timeout: time.Minute}
	if worked, err := worker.ProcessOne(ctx); err != nil || !worked {
		t.Fatalf("worker: worked=%t, err=%v", worked, err)
	}

	request := func(method, path string, body url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body.Encode()))
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	draft := request(http.MethodGet, path, nil)
	if draft.Code != http.StatusOK || !strings.Contains(draft.Body.String(), "Болт М8×30 — 2 коробки") ||
		!strings.Contains(draft.Body.String(), "Several products match this line") {
		t.Fatalf("draft did not expose the ambiguous source row: %d", draft.Code)
	}
	if response := request(http.MethodGet, path+"/export.csv", nil); response.Code != http.StatusConflict {
		t.Fatalf("unapproved export: status=%d", response.Code)
	}

	fields := url.Values{
		"checked": {"yes"},
		"sku0":    {"BOLT-M8-30-ZN"}, "quantity0": {"2"}, "unit0": {"box"},
		"sku1": {"WASHER-M8-ZN"}, "quantity1": {"12"}, "unit1": {"ea"},
		"sku2": {"BOLT-M8-30-A2"}, "quantity2": {"2"}, "unit2": {"box"},
		"sku3": {"NUT-M8-ZN"}, "quantity3": {"40"}, "unit3": {"ea"},
	}
	if invalid := request(http.MethodPost, path+"/approve", fields); invalid.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(invalid.Body.String(), "box size is undefined") {
		t.Fatalf("invalid approval returned HTTP %d", invalid.Code)
	}
	fields.Set("sku2", "BOLT-M8-30-ZN")
	if approved := request(http.MethodPost, path+"/approve", fields); approved.Code != http.StatusSeeOther {
		t.Fatalf("approve: %d %q", approved.Code, approved.Body.String())
	}
	export := request(http.MethodGet, path+"/export.csv", nil)
	if export.Code != http.StatusOK {
		t.Fatalf("export returned HTTP %d", export.Code)
	}
	rows, err := csv.NewReader(export.Body).ReadAll()
	if err != nil || len(rows) != 5 || rows[1][1] != "BOLT-M8-30-ZN" || rows[1][4] != "100" || rows[4][4] != "40" {
		t.Fatalf("CSV rows: %v, %v", rows, err)
	}
}
