package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

		var source []struct {
			ID   int    `json:"line_id"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &source); err != nil {
			http.Error(w, "expected numbered PDF lines", http.StatusBadRequest)
			return
		}
		ids := make(map[string]int, len(source))
		for _, line := range source {
			ids[line.Text] = line.ID
		}
		type extractedRow struct {
			ID       int    `json:"line_id"`
			Item     string `json:"item"`
			Quantity int    `json:"quantity"`
			Unit     string `json:"unit"`
		}
		payload, err := json.Marshal(map[string][]extractedRow{"lines": {
			{ids["Zinc bolt M8x30 - 2 boxes"], "Zinc bolt M8x30", quantity, "boxes"},
			{ids["Washer M8 - 12 pcs"], "Washer M8", 12, "pcs"},
			{ids["Болт М8×30 — 2 коробки"], "Болт М8×30", 2, "коробки"},
			{ids["Гайка М8 — 40 штук"], "Гайка М8", 40, "штук"},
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
