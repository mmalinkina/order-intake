# Order Intake

A Go service for a small wholesale distributor. Upload a purchase-order PDF, check the extracted lines against a hardware catalogue, approve the draft, and download an ERP-ready CSV.

## Try the live demo

[Open Order Intake](https://mmalinkina.github.io/order-intake/) · [Download the sample purchase order](https://mmalinkina.github.io/order-intake/purchase-order.pdf)

1. Select **Use sample PDF**, or upload the bilingual sample yourself.
2. Review the four rows against the source PDF. For the ambiguous M8×30 bolt, select `BOLT-M8-30-ZN` to assume the customer confirmed zinc plating.
3. Confirm the review and select **Approve & export CSV**. Two boxes of zinc M8×30 bolts equal 100 pieces.

The public demo runs the Go PDF parser, rules engine, catalogue checks, and CSV export in your browser via WebAssembly. Files stay in the browser and reloading clears the review. Run the full service locally to try the PostgreSQL queue, duplicate detection, and optional Ollama extractor.

## Run the full service locally

Requirements: Docker with the Compose plugin and free local ports 8080 and 55432.
Clone the repository and run the following from its root.

```sh
docker compose up --build
```

Open [localhost:8080](http://127.0.0.1:8080). The default rules engine runs without a model or API key.

1. Upload `demo/purchase-order.pdf` and refresh the order status if the worker is still running.
2. Upload the same file again. Both uploads lead to the same order ID.
3. Review the four rows. The Russian M8×30 bolt description matches two catalogue entries. For the demo, assume the customer confirmed zinc plating and choose `BOLT-M8-30-ZN`.
4. Check the confirmation box, approve, and download the CSV. Two boxes of zinc M8×30 bolts equal 100 pieces. Stainless M8×30 bolts are sold in pieces because the catalogue has no box size for that SKU.

The CSV contains `order_id`, `sku`, `quantity`, `unit`, and `total_pieces`.
The original quantity and unit are retained alongside the calculated piece count.

You can also run the service directly with Go 1.24 or newer and a running PostgreSQL instance. Create an empty database named `order_intake` using your local PostgreSQL role, then run:

```sh
DATABASE_URL='postgres:///order_intake?host=localhost&sslmode=disable' \
  go run ./cmd/order-intake serve
```

For PostgreSQL started with `docker compose up -d db`, use
`postgres://intake:local-dev-only@127.0.0.1:55432/intake?sslmode=disable`
as the database URL. The service creates its schema on startup.

### Check application readiness

With the service running, request the readiness endpoint.

```sh
curl -i http://127.0.0.1:8080/readyz
```

The app returns HTTP `200` when it can reach PostgreSQL and HTTP `503` when
the database check fails or times out. This tells a deployment tool whether
the app can accept traffic that depends on the database.

## Optional model extraction

Run Ollama locally and download the model:

```sh
ollama pull qwen2.5:3b
```

Set `EXTRACTOR=ollama` when starting the Go service. Its defaults are
`OLLAMA_URL=http://127.0.0.1:11434` and `OLLAMA_MODEL=qwen2.5:3b`.
For the Compose app on Docker Desktop, use `EXTRACTOR=ollama docker compose up --build`.
The Compose default is `http://host.docker.internal:11434`. Use a reachable
`OLLAMA_URL` override if your runtime uses a different host address.

| Setting | Default | Purpose |
| --- | --- | --- |
| `EXTRACTOR` | `rules` | Select `rules` or `ollama` for the worker |
| `MODEL_BUDGET_MICROS` | `0` | Maximum reserved cost per order |
| `MODEL_CALL_COST_MICROS` | `0` | Estimated upper cost per call in the same integer micro-units |
| `MODEL_TIMEOUT` | `15s` | Per-call limit, shorter than the two-minute processing deadline |

The worker reserves the estimate before each call. Reservations count against
the order across retries, including when actual usage is unknown. A zero-cost
estimate lets local Ollama run with a zero budget. The limit uses configured
estimates rather than provider billing data.

If the model times out or the budget is exhausted, the worker tries the rules
extractor and marks the draft for manual review. If the rules extractor cannot
prepare a draft, the order shows the failure and the original PDF remains
available for download.

## Evaluate extraction

Run both extractors on the same 33 annotated Russian and English text examples:

```sh
go run ./cmd/order-intake evaluate -engine both
```

Use `-engine rules` for the offline baseline. On the included dataset the rules engine
matches **23 of 33 documents and 25 of 34 expected rows**. A row is exact when its page,
source text, quantity, unit, and suggested SKU agree with the annotation. An empty
expected SKU means the operator should choose a product. The report lists document
mismatches and prints incorrect SKU suggestions, extraction errors, and p95 latency.

The main dataset is synthetic and begins at extracted PDF text. The manifest at
[demo/eval-pdf.json](demo/eval-pdf.json) starts from the bilingual sample PDF.
Each example in an evaluation manifest can reference a local `pdf` beside the
manifest or include pre-extracted `pages`. Both engines receive the same pages.

### Compare a model candidate with the baseline

Set `OLLAMA_MODEL` to the candidate model already installed in Ollama. With the
baseline model also installed, run:

```sh
OLLAMA_MODEL=qwen2.5:1.5b go run ./cmd/order-intake evaluate -engine ollama \
  -baseline-model qwen2.5:0.5b -data demo/eval-pdf.json
```

The comparison lists changed orders and shows the expected, baseline, and candidate
rows with page numbers, evidence, quantities, units, and suggested SKUs. A document
regresses when it changes from an exact match to a mismatch. Add `-json` to record
both runs and their differences for analysis. Latency measures extraction after
the PDF text is available. The included PDF exercises the comparison workflow;
broader accuracy estimates require a separate representative dataset.

## Real-model benchmark

Runs on 11–12 December 2026 used Ollama 0.40.21 on an Apple M4 with 16 GB of RAM.
Both Qwen2.5 models used Q4_K_M weights, temperature 0, and the same seven
synthetic searchable PDFs with 22 annotated order rows. The PDFs include English
and Russian orders, quantity-first lines, labelled fields, and ambiguous SKUs.

| Extractor | PDFs accepted | Exact PDFs | Exact rows | p95 extraction time |
| --- | ---: | ---: | ---: | ---: |
| Rules | 7/7 | 4/7 | 14/22 | 0.11 ms |
| Qwen2.5 0.5B, quoted text | 0/7 | 0/7 | 0/22 | 2.47 s |
| Qwen2.5 0.5B, numbered lines | 3/7 | 0/7 | 0/22 | 3.57 s |
| Qwen2.5 1.5B, quoted text | 1/7 | 0/7 | 0/22 | 7.29 s |
| Qwen2.5 1.5B, numbered lines | 4/7 | 0/7 | 5/22 | 2.88 s |

The updated adapter sends numbered PDF lines and restores the original page and
text from each ID. It rejects unknown and repeated IDs and still checks that the
product name occurs on the cited line. Both models completed three more PDFs
without a validation error. The 1.5B model produced five exact rows. It also
returned an order header as an extra item in every accepted PDF, which helped
keep the exact-document score at zero.

An accepted PDF is one for which extraction returned without error. An exact
PDF has every annotated row correct and zero extra rows. The benchmark measures
the full extractor on a small synthetic sample. Latency starts after PDF text
extraction and includes the first model load. At seven samples, p95 is the
slowest observed run.

With Ollama running locally, reproduce the numbered-line comparison from the repository root.

```sh
ollama pull qwen2.5:0.5b
ollama pull qwen2.5:1.5b
go run ./cmd/order-intake evaluate -engine rules -data demo/benchmark/manifest.json
OLLAMA_MODEL=qwen2.5:1.5b go run ./cmd/order-intake evaluate \
  -engine ollama -baseline-model qwen2.5:0.5b -data demo/benchmark/manifest.json -json
```

The measured model comparison returned exit code 1 after writing its JSON
report because some documents failed extraction. Model digest prefixes were
a8b0c5157701 (0.5B) and 65ec06548149 (1.5B).

[PDF manifest and annotations](demo/benchmark/manifest.json) ·
[Rules report](demo/benchmark/rules-results.json) ·
[Quoted-text report](demo/benchmark/ollama-results.json) ·
[Numbered-line report](demo/benchmark/line-id-results.json)

### Inspect a benchmark result

In the [numbered-line report](demo/benchmark/line-id-results.json), find the model in
`runs`, then the PDF by ID in `documents`. An `error` field explains a failed
extraction. For other mismatches, compare the annotated rows in `expected` with
the extracted rows in `actual`.

- For `qwen2.5:1.5b`, `po-1048-bilingual` fails evidence validation because an
  item name is missing from its cited source row.
- The same model completes `en-list` but returns four rows for three items. It
  includes the purchase order header and leaves the units blank on all three
  item rows.

## What to read first

| Code | Responsibility |
| --- | --- |
| [internal/intake](internal/intake) | PDF text, evidence checks, extraction adapters, catalogue rules, evaluation |
| [internal/postgres](internal/postgres) | Durable queue, lease ownership, duplicate detection, approval |
| [internal/web](internal/web) | Upload, operator review, original PDF download, CSV export |
| [cmd/order-intake](cmd/order-intake) | Configuration, HTTP server and worker lifecycle, evaluation CLI |

## Architecture decisions

- **Keep the queue and orders in PostgreSQL.** The worker takes a short lease
  using `FOR UPDATE SKIP LOCKED` and extracts outside the transaction. The attempt
  number and lease expiry guard each result write. This keeps the deployment to
  one database. It also makes job polling and lease recovery part of the database
  workload. Work is delivered at least once, so a failed attempt may repeat a
  model call. The unique PDF hash and atomic approval protect the saved order.
- **Let the model propose lines and keep catalogue decisions in Go.** Go checks
  each referenced PDF line ID, restores its original text and page, and checks
  the product name against that text. Go also matches catalogue aliases and
  applies packaging rules. The operator checks completeness and resolves ambiguity before
  export. Manual review takes time and catches cases that schema validation alone
  cannot resolve, such as a skipped PDF row or a quantity taken from the wrong field.
- **Keep a reproducible rules baseline.** The current CLI measures exact rows,
  wrong SKU suggestions and latency on the same fixtures for each extractor. The
  service runs the configured extractor with a per-attempt deadline. The synthetic
  evaluation measures extraction and catalogue matching on sample text. The
  separate integration suite exercises persistence, recovery, and review.

This is a local, single-catalogue demo for trusted text PDFs. The input limits are 5 MiB, 12 pages, 24,000 bytes of extracted text, and 50 extracted order rows. The model path accepts Russian and English
text. The rules path recognises lines such as `Washer M8 - 12 pcs`. Original PDFs
and approved line data are stored in PostgreSQL. `docker compose down` stops the
containers and preserves the data volume.

## Tests

```sh
go test ./...
go vet ./...
```

Start the test database with `docker compose up -d db`. Run the integration
suite against a PostgreSQL role with permission to create
schemas in a scratch database. The suite creates and drops its own isolated schemas.

```sh
TEST_DATABASE_URL='postgres://intake:local-dev-only@127.0.0.1:55432/intake?sslmode=disable' \
  go test -race -count=1 ./...
```

The integration tests cover concurrent duplicate uploads, lease recovery and stale
worker writes, approval, and the complete PDF-to-CSV flow. The Ollama adapter test
uses a controlled HTTP response to check the request contract and evidence validation.

### GitHub Actions

CI runs on pull requests and pushes to main. It starts a temporary PostgreSQL
service and sets TEST_DATABASE_URL so the storage tests and PDF-to-CSV workflow
test run along with the unit tests. The workflow also runs go vet. The model
adapter tests use simulated Ollama responses.

### Verify the browser demo

GitHub Actions runs the PDF-to-CSV browser tests before publishing to Pages.
The tests check the downloaded sample, catalogue review, CSV contents, and
whether a failed upload preserves edits to the current order.

With Go 1.24 or newer, Node.js 24, and Python 3 installed, run from the repository root.

```sh
demo_site="$(mktemp -d)"
sh demo/build-site.sh "$demo_site"
npm --prefix demo/browser-test ci
(cd demo/browser-test && npx playwright install chromium)
ORDER_INTAKE_SITE_DIR="$demo_site" npm --prefix demo/browser-test test
```
