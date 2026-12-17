package intake

import (
	"context"
	"testing"
	"time"
)

type evaluationExtractor func(context.Context, []string) ([]Line, error)

func (f evaluationExtractor) Extract(ctx context.Context, pages []string) ([]Line, error) {
	return f(ctx, pages)
}

func TestComparisonShowsOrderWithChangedQuantity(t *testing.T) {
	const document = "Washer M8 - 12 pcs"
	examples := []Example{{ID: "sample-order", Pages: []string{document}, Want: []ExpectedLine{
		{Page: 1, Source: document, Quantity: 12, Unit: "ea", SKU: "WASHER-M8-ZN"},
	}}}
	candidate := evaluationExtractor(func(context.Context, []string) ([]Line, error) {
		return []Line{{Page: 1, Source: document, Item: "Washer M8", Quantity: 2, Unit: "pcs"}}, nil
	})
	baselineResult := Evaluate(t.Context(), examples, Rules{}, DemoCatalog(), time.Second)
	candidateResult := Evaluate(t.Context(), examples, candidate, DemoCatalog(), time.Second)
	changes, err := CompareEvaluations(baselineResult, candidateResult)
	if err != nil || len(changes) != 1 {
		t.Fatalf("comparison = %+v, %v", changes, err)
	}
	got := changes[0]
	if got.Status != "regressed" || got.Before.ID != "sample-order" ||
		got.Before.Actual[0].Quantity != 12 || got.After.Actual[0].Quantity != 2 ||
		got.After.Expected[0].Quantity != 12 {
		t.Fatalf("unexpected regression: %+v", got)
	}
}

func TestComparisonIgnoresOrderOfEquivalentRows(t *testing.T) {
	pages := []string{"Washer M8 - 12 pcs\nNut M8 - 7 pcs"}
	examples := []Example{{ID: "two-lines", Pages: pages, Want: []ExpectedLine{
		{Page: 1, Source: "Washer M8 - 12 pcs", Quantity: 12, Unit: "ea", SKU: "WASHER-M8-ZN"},
		{Page: 1, Source: "Nut M8 - 7 pcs", Quantity: 7, Unit: "ea", SKU: "NUT-M8-ZN"},
	}}}
	candidate := evaluationExtractor(func(ctx context.Context, pages []string) ([]Line, error) {
		lines, err := (Rules{}).Extract(ctx, pages)
		if err != nil {
			return nil, err
		}
		lines[0], lines[1] = lines[1], lines[0]
		return lines, nil
	})
	baselineResult := Evaluate(t.Context(), examples, Rules{}, DemoCatalog(), time.Second)
	candidateResult := Evaluate(t.Context(), examples, candidate, DemoCatalog(), time.Second)
	changes, err := CompareEvaluations(baselineResult, candidateResult)
	if err != nil || len(changes) != 0 || !candidateResult.Documents[0].Exact {
		t.Fatalf("equivalent results were flagged: %+v, %v", changes, err)
	}
}

func TestEvaluationMatchesCorrectRowEvenAfterAnExtraPrediction(t *testing.T) {
	const document = "Washer M8 - 12 pcs"
	examples := []Example{{ID: "duplicate", Pages: []string{document}, Want: []ExpectedLine{
		{Page: 1, Source: document, Quantity: 12, Unit: "ea", SKU: "WASHER-M8-ZN"},
	}}}
	extractor := evaluationExtractor(func(context.Context, []string) ([]Line, error) {
		return []Line{
			{Page: 1, Source: document, Item: "Washer M8", Quantity: 2, Unit: "pcs"},
			{Page: 1, Source: document, Item: "Washer M8", Quantity: 12, Unit: "pcs"},
		}, nil
	})
	report := Evaluate(t.Context(), examples, extractor, DemoCatalog(), time.Second)
	if report.ExactLines != 1 || report.ExactCases != 0 || report.WrongSuggestions != 1 {
		t.Fatalf("unexpected report for extra prediction: %+v", report)
	}
}

func TestComparisonRejectsDifferentAnnotationsForSamePDF(t *testing.T) {
	before := EvalReport{Documents: []DocumentResult{{
		ID: "po-42", Expected: []ExpectedLine{{Page: 1, Source: "Washer M8", Quantity: 12, Unit: "ea"}},
	}}}
	after := EvalReport{Documents: []DocumentResult{{
		ID: "po-42", Expected: []ExpectedLine{{Page: 1, Source: "Washer M8", Quantity: 24, Unit: "ea"}},
	}}}
	if changes, err := CompareEvaluations(before, after); err == nil || changes != nil {
		t.Fatalf("comparison returned %v, %v for different annotations", changes, err)
	}
}
