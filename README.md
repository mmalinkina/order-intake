# Order Intake

A Go project for routing wholesale purchase orders under time, cost and quality constraints.

This first slice selects a route for an order. It uses a rules result after the caller validates it, considers a model call when the budget and deadline permit it, and otherwise recommends manual review. Every decision carries a reason so the caller can record it.

Budget values use integer micro-units of one configured currency. The quote contains an upper bound on the model call cost. Its time allowance covers the call and downstream validation. The caller computes the remaining time from the order deadline, including time already spent in the queue. The routing decision uses a budget snapshot. The executor will still need to reserve the quoted amount atomically before contacting a provider.

Run the policy tests with:

    go test ./...
