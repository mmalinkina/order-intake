package intake

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestOllamaExtractChecksEvidenceAndCompletion(t *testing.T) {
	const document = "Шайба М8 — 8 шт."
	for _, tt := range []struct {
		name       string
		doneReason string
		payload    string
		wantError  bool
	}{
		{"valid response", "stop", `{"lines":[{"line_id":2,"item":"Шайба М8","quantity":8,"unit":"шт."}]}`, false},
		{"unsupported evidence", "stop", `{"lines":[{"line_id":2,"item":"Болт М8","quantity":8,"unit":"шт."}]}`, true},
		{"unknown ID", "stop", `{"lines":[{"line_id":3,"item":"Шайба М8","quantity":8,"unit":"шт."}]}`, true},
		{"duplicate ID", "stop", `{"lines":[{"line_id":2,"item":"Шайба М8","quantity":8,"unit":"шт."},{"line_id":2,"item":"Шайба М8","quantity":8,"unit":"шт."}]}`, true},
		{"truncated generation", "length", `{"lines":[]}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				defer req.Body.Close()
				var body struct {
					Model    string          `json:"model"`
					Format   json.RawMessage `json:"format"`
					Stream   bool            `json:"stream"`
					Messages []struct {
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if req.Method != http.MethodPost || req.URL.Path != "/api/chat" || body.Model != "demo-model" ||
					body.Stream || !strings.Contains(string(body.Format), `"required"`) ||
					len(body.Messages) != 2 || !strings.Contains(body.Messages[1].Content, document) {
					t.Fatalf("invalid Ollama request: %s %s %+v", req.Method, req.URL, body)
				}
				reply, err := json.Marshal(map[string]any{
					"done": true, "done_reason": tt.doneReason,
					"message": map[string]string{"role": "assistant", "content": tt.payload},
				})
				if err != nil {
					t.Fatal(err)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(reply)))}, nil
			})}
			extractor := Ollama{Client: client, BaseURL: "http://ollama.test", Model: "demo-model"}
			lines, err := extractor.Extract(t.Context(), []string{"Header", "\n" + document})
			if (err != nil) != tt.wantError {
				t.Fatalf("lines=%+v error=%v; wantError=%t", lines, err, tt.wantError)
			}
			if !tt.wantError && (len(lines) != 1 || lines[0].Page != 2 || lines[0].Source != document || lines[0].Quantity != 8 || NormalizeUnit(lines[0].Unit) != "ea") {
				t.Fatalf("unexpected order lines: %+v", lines)
			}
		})
	}
}
