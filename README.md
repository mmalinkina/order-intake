# Order Intake

A Go project for routing wholesale purchase orders under time, cost and quality constraints.

This first slice selects a route for an order. It uses a rules result after the caller validates it, considers a model call when the budget and deadline permit it, and otherwise recommends manual review. Every decision carries a reason so the caller can record it.

Budget values use integer micro-units of one configured currency. The quote contains an upper bound on the model call cost. Its time allowance covers the call and downstream validation. The caller computes the remaining time from the order deadline, including time already spent in the queue. The routing decision uses a budget snapshot. The executor will still need to reserve the quoted amount atomically before contacting a provider.

Run the policy tests with:

    go test ./...

## Purchase-order input

The reader extracts page text from searchable PDFs with explicit document size, page count, and extracted-text limits. The bilingual fixture in [demo/purchase-order.pdf](demo/purchase-order.pdf) covers English and Russian order lines.

The rules extractor understands rows such as the phrase “Washer M8 - 12 pcs”. It retains each source line and page number. The catalogue suggests a SKU only for a unique match and converts confirmed box quantities into pieces when the catalogue defines the pack size. Ambiguous product descriptions are left for operator review.

Run the document and catalogue tests with:

    go test ./internal/intake

## Evaluation and regression detection

The evaluator compares extracted rows against annotated orders. An exact match
requires the correct source page, source text, quantity, unit, and suggested SKU.
It records both document-level and row-level results, the number of incorrect
SKU suggestions, and p95 extraction latency.

A comparison uses the same annotated documents for both runs. It reports a
regression when an exact order becomes incorrect and an improvement when an
incorrect order becomes exact. A change in row order alone has no effect.

Run the evaluation regression tests with:

    go test ./internal/intake -run 'TestComparison|TestEvaluation'

### Run an evaluation

Run the offline rules baseline against the included PDF:

    go run ./cmd/order-intake evaluate -engine rules -data demo/eval-pdf.json

For a comparison, start local Ollama and install both chosen model tags. Set
OLLAMA_MODEL to the candidate and pass the baseline tag explicitly:

    OLLAMA_MODEL=qwen2.5:7b go run ./cmd/order-intake evaluate -engine ollama -baseline-model qwen2.5:3b -data demo/eval-pdf.json -json

The manifest accepts either a PDF path relative to the manifest or extracted
pages for each document. The JSON report includes both runs and the changed
orders. Latency measures extraction after PDF text is available. The included
fixtures demonstrate the workflow. A representative corpus is needed for
claims about model quality.
