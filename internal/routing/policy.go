package routing

import "time"

type Route string

const (
	RouteRules  Route = "rules"
	RouteModel  Route = "model"
	RouteReview Route = "review"
)

type Reason string

const (
	ValidatedDraft     Reason = "validated_draft"
	WithinLimits       Reason = "within_limits"
	InsufficientBudget Reason = "insufficient_budget"
	InsufficientTime   Reason = "insufficient_time"
	NoUsableQuote      Reason = "no_usable_quote"
)

type ModelQuote struct {
	MaxCostMicros int64
	RequiredTime  time.Duration
}

type Input struct {
	RulesValidated bool
	BudgetMicros   int64
	TimeRemaining  time.Duration
	Model          *ModelQuote
}

type Decision struct {
	Route  Route
	Reason Reason
}

func Decide(input Input) Decision {
	switch {
	case input.RulesValidated:
		return Decision{RouteRules, ValidatedDraft}
	case input.Model == nil || input.Model.MaxCostMicros < 0 || input.Model.RequiredTime <= 0:
		return Decision{RouteReview, NoUsableQuote}
	case input.TimeRemaining < input.Model.RequiredTime:
		return Decision{RouteReview, InsufficientTime}
	case input.BudgetMicros < input.Model.MaxCostMicros:
		return Decision{RouteReview, InsufficientBudget}
	default:
		return Decision{RouteModel, WithinLimits}
	}
}
