package routing

import (
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	quote := ModelQuote{MaxCostMicros: 900, RequiredTime: 800 * time.Millisecond}

	for _, test := range []struct {
		name  string
		input Input
		want  Decision
	}{
		{
			name:  "already validated draft does not spend model budget",
			input: Input{RulesValidated: true},
			want:  Decision{RouteRules, ValidatedDraft},
		},
		{
			name: "model fits the exact remaining budget and time",
			input: Input{
				BudgetMicros: 900, TimeRemaining: 800 * time.Millisecond, Model: &quote,
			},
			want: Decision{RouteModel, WithinLimits},
		},
		{
			name: "one micro-unit over budget goes to review",
			input: Input{
				BudgetMicros: 899, TimeRemaining: time.Second, Model: &quote,
			},
			want: Decision{RouteReview, InsufficientBudget},
		},
		{
			name: "time required includes post-call work",
			input: Input{
				BudgetMicros: 900, TimeRemaining: 799 * time.Millisecond, Model: &quote,
			},
			want: Decision{RouteReview, InsufficientTime},
		},
		{
			name:  "missing model estimate goes to review",
			input: Input{BudgetMicros: 1000, TimeRemaining: time.Second},
			want:  Decision{RouteReview, NoUsableQuote},
		},
		{
			name: "model without bounded call time goes to review",
			input: Input{
				BudgetMicros: 1000, TimeRemaining: time.Second,
				Model: &ModelQuote{MaxCostMicros: 50},
			},
			want: Decision{RouteReview, NoUsableQuote},
		},
		{
			name: "negative cost estimate goes to review",
			input: Input{
				BudgetMicros: 1000, TimeRemaining: time.Second,
				Model: &ModelQuote{MaxCostMicros: -1, RequiredTime: time.Millisecond},
			},
			want: Decision{RouteReview, NoUsableQuote},
		},
		{
			name: "explicitly zero-cost call still needs time",
			input: Input{
				TimeRemaining: time.Second,
				Model:         &ModelQuote{RequiredTime: time.Millisecond},
			},
			want: Decision{RouteModel, WithinLimits},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := Decide(test.input); got != test.want {
				t.Fatalf("Decide(%+v) = %+v, want %+v", test.input, got, test.want)
			}
		})
	}
}
