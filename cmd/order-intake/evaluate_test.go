package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mmalinkina/order-intake/internal/intake"
)

func TestEvaluateComparesTwoModelResponsesOnSamePDF(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad model request", http.StatusBadRequest)
			return
		}
		if r.URL.Path != "/api/chat" || len(req.Messages) != 2 ||
			!strings.Contains(req.Messages[1].Content, "Гайка М8 — 40 штук") {
			http.Error(w, "expected the bilingual PDF text", http.StatusBadRequest)
			return
		}
		quantity := 2
		switch req.Model {
		case "reference-model":
		case "candidate-model":
			quantity = 1
		default:
			http.Error(w, "unknown model", http.StatusBadRequest)
			return
		}

		payload, err := json.Marshal(struct {
			Lines []intake.Line `json:"lines"`
		}{Lines: []intake.Line{
			{Page: 1, Source: "Zinc bolt M8x30 - 2 boxes", Item: "Zinc bolt M8x30", Quantity: quantity, Unit: "boxes"},
			{Page: 1, Source: "Washer M8 - 12 pcs", Item: "Washer M8", Quantity: 12, Unit: "pcs"},
			{Page: 2, Source: "Болт М8×30 — 2 коробки", Item: "Болт М8×30", Quantity: 2, Unit: "коробки"},
			{Page: 2, Source: "Гайка М8 — 40 штук", Item: "Гайка М8", Quantity: 40, Unit: "штук"},
		}})
		if err != nil {
			http.Error(w, "bad answer", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"done": true, "done_reason": "stop",
			"message": map[string]string{"role": "assistant", "content": string(payload)},
		})
	}))
	defer provider.Close()
	t.Setenv("OLLAMA_URL", provider.URL)
	t.Setenv("OLLAMA_MODEL", "candidate-model")

	args := []string{"-engine", "ollama", "-baseline-model", "reference-model", "-json", "-data", "../../demo/eval-pdf.json"}
	var out, diagnostics bytes.Buffer
	if err := evaluate(t.Context(), args, &out, &diagnostics); err != nil {
		t.Fatalf("evaluate: %v\n%s", err, diagnostics.String())
	}
	var report replayReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Runs) != 2 || report.Runs[0].Engine != "Ollama · reference-model" ||
		report.Runs[1].Engine != "Ollama · candidate-model" || len(report.Changes) != 1 {
		t.Fatalf("unexpected comparison: %+v", report)
	}
	change := report.Changes[0]
	if change.Status != "regressed" || change.Before.ID != "po-1048-bilingual" ||
		change.Before.Actual[0].Quantity != 2 || change.After.Actual[0].Quantity != 1 {
		t.Fatalf("unexpected quantity regression: %+v", change)
	}
}
