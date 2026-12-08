package intake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

type ExpectedLine struct {
	Page     int    `json:"page"`
	Source   string `json:"source"`
	Quantity int    `json:"quantity"`
	Unit     string `json:"unit"`
	SKU      string `json:"sku"`
}

type Example struct {
	ID    string         `json:"id"`
	PDF   string         `json:"pdf,omitempty"`
	Pages []string       `json:"pages,omitempty"`
	Want  []ExpectedLine `json:"want"`
}

type EvalReport struct {
	Cases            int              `json:"cases"`
	ExactCases       int              `json:"exact_cases"`
	ExpectedLines    int              `json:"expected_lines"`
	PredictedLines   int              `json:"predicted_lines"`
	ExactLines       int              `json:"exact_lines"`
	WrongSuggestions int              `json:"wrong_sku_suggestions"`
	Errors           int              `json:"extraction_errors"`
	P95              time.Duration    `json:"p95_ns"`
	Documents        []DocumentResult `json:"documents"`
}

type DocumentResult struct {
	ID       string         `json:"id"`
	Exact    bool           `json:"exact"`
	Expected []ExpectedLine `json:"expected"`
	Actual   []ExpectedLine `json:"actual"`
	Latency  time.Duration  `json:"latency_ns"`
	Error    string         `json:"error,omitempty"`
}

type DocumentChange struct {
	Status string         `json:"status"`
	Before DocumentResult `json:"before"`
	After  DocumentResult `json:"after"`
}

func Evaluate(ctx context.Context, examples []Example, extractor Extractor, catalog Catalog, timeout time.Duration) EvalReport {
	report := EvalReport{Documents: make([]DocumentResult, 0, len(examples))}
	latencies := make([]time.Duration, 0, len(examples))
	for _, example := range examples {
		if ctx.Err() != nil {
			break
		}
		report.ExpectedLines += len(example.Want)
		start := time.Now()
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		lines, err := extractor.Extract(runCtx, example.Pages)
		cancel()

		result := DocumentResult{
			ID:       example.ID,
			Expected: example.Want,
			Actual:   make([]ExpectedLine, 0, len(lines)),
			Latency:  time.Since(start),
		}
		if err != nil && !errors.Is(err, ErrNoLines) {
			result.Error = err.Error()
			report.Errors++
		} else if err == nil {
			for _, line := range lines {
				result.Actual = append(result.Actual, ExpectedLine{
					Page:     line.Page,
					Source:   line.Source,
					Quantity: line.Quantity,
					Unit:     NormalizeUnit(line.Unit),
					SKU:      catalog.Review(line).SuggestedSKU,
				})
			}
		}

		if result.Error == "" {
			exact, incorrectSKUs := compareLines(result.Expected, result.Actual)
			report.PredictedLines += len(result.Actual)
			report.ExactLines += exact
			report.WrongSuggestions += incorrectSKUs
			result.Exact = exact == len(result.Expected) && exact == len(result.Actual)
			if result.Exact {
				report.ExactCases++
			}
		}

		report.Documents = append(report.Documents, result)
		latencies = append(latencies, result.Latency)
	}

	report.Cases = len(report.Documents)
	if report.Cases > 0 {
		slices.Sort(latencies)
		report.P95 = latencies[(report.Cases*95+99)/100-1]
	}
	return report
}

func compareLines(expected, actual []ExpectedLine) (exact, wrongSKUs int) {
	remaining := slices.Clone(expected)
	for index := range remaining {
		remaining[index].Source = normalizeEvidence(remaining[index].Source)
	}
	extra := make([]ExpectedLine, 0)
	for _, line := range actual {
		line.Source = normalizeEvidence(line.Source)
		index := slices.Index(remaining, line)
		if index >= 0 {
			exact++
			remaining = slices.Delete(remaining, index, index+1)
			continue
		}
		extra = append(extra, line)
	}

	for _, line := range extra {
		index := matchingEvidence(remaining, line)
		if line.SKU != "" && (index < 0 || line.SKU != remaining[index].SKU) {
			wrongSKUs++
		}
		if index >= 0 {
			remaining = slices.Delete(remaining, index, index+1)
		}
	}
	return exact, wrongSKUs
}

func matchingEvidence(expected []ExpectedLine, line ExpectedLine) int {
	first := -1
	for index, want := range expected {
		if want.Page != line.Page || want.Source != line.Source {
			continue
		}
		if want.SKU == line.SKU {
			return index
		}
		if first < 0 {
			first = index
		}
	}
	return first
}

func CompareEvaluations(baseline, candidate EvalReport) ([]DocumentChange, error) {
	if len(baseline.Documents) != len(candidate.Documents) {
		return nil, errors.New("compared runs contain different numbers of documents")
	}

	changes := make([]DocumentChange, 0)
	for index, before := range baseline.Documents {
		after := candidate.Documents[index]
		if before.ID != after.ID || !sameLines(before.Expected, after.Expected) {
			return nil, fmt.Errorf("compared runs use different fixtures at position %d", index+1)
		}
		if before.Error == after.Error && sameLines(before.Actual, after.Actual) {
			continue
		}

		status := "changed"
		switch {
		case before.Exact && !after.Exact:
			status = "regressed"
		case !before.Exact && after.Exact:
			status = "improved"
		}
		changes = append(changes, DocumentChange{Status: status, Before: before, After: after})
	}
	return changes, nil
}

func sameLines(left, right []ExpectedLine) bool {
	exact, _ := compareLines(left, right)
	return exact == len(left) && exact == len(right)
}
