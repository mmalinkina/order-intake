package web

const pageHTML = `{{define "head"}}<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{if .Order}}Order #{{.Order.ID}} · {{end}}Order Intake</title>
  <link rel="stylesheet" href="/styles.css">
</head>
<body>
<header class="masthead">
  <div class="wrap masthead-inner">
    <a class="brand" href="/">Order Intake</a>
  </div>
</header>
{{end}}
{{define "home"}}
{{template "head" .}}
<main class="wrap">
  <h1>Incoming orders</h1>
  <section class="panel upload" aria-labelledby="upload-title">
    <div><h2 id="upload-title">New purchase order</h2><p>Choose a searchable PDF up to 5 MB</p></div>
    <form method="post" action="/orders" enctype="multipart/form-data">
      <label class="sr-only" for="pdf">Purchase order PDF</label>
      <input id="pdf" type="file" name="pdf" accept="application/pdf,.pdf" required>
      <button>Upload PDF</button>
    </form>
  </section>
  {{if .Error}}<p class="error" role="alert">{{trimPeriod .Error}}</p>{{end}}
  {{if .Orders}}
  <section class="panel table-scroll" aria-label="Recent orders">
    <table>
      <thead><tr><th scope="col">Order</th><th scope="col">Received</th><th scope="col">Status</th></tr></thead>
      <tbody>{{range .Orders}}
        <tr><td><a href="/orders/{{.ID}}">{{.Filename}}</a><span class="subtle"> #{{.ID}}</span></td>
          <td><time datetime="{{.CreatedAt.UTC.Format "2006-01-02T15:04:05Z"}}">{{.CreatedAt.UTC.Format "02 Jan 2006, 15:04 UTC"}}</time></td>
          <td><span class="status {{.Status}}">{{status .Status}}</span></td></tr>
      {{end}}</tbody>
    </table>
  </section>
  {{else}}<p class="empty">Uploaded orders will appear here</p>{{end}}
</main>
</body></html>
{{end}}
{{define "order"}}
{{template "head" .}}
<main class="wrap">
  <a class="back" href="/">← All orders</a>
  <div class="order-header">
    <div><p class="subtle order-number">Order #{{.Order.ID}}</p><h1>{{.Order.Filename}}</h1></div>
    <span class="status {{.Order.Status}}">{{status .Order.Status}}</span>
  </div>
  <div class="actions">
    <a class="secondary" href="/orders/{{.Order.ID}}/original.pdf">Download original PDF</a>
    {{if eq .Order.Status "approved"}}<a class="button" href="/orders/{{.Order.ID}}/export.csv">Download CSV</a>{{end}}
    {{if or (eq .Order.Status "queued") (eq .Order.Status "processing")}}<a class="secondary" href="/orders/{{.Order.ID}}">Refresh status</a>{{end}}
  </div>
  {{if .Error}}<p class="error" role="alert">{{trimPeriod .Error}}</p>{{end}}
  {{if .Order.LastError}}<p class="error" role="status">{{trimPeriod .Order.LastError}}</p>{{end}}

  {{if eq .Order.Status "ready"}}
  <section aria-labelledby="review-title">
    <h2 id="review-title">Review extracted lines</h2>
    <p>Check that all items, SKUs, quantities and units match the original PDF</p>
    <form method="post" action="/orders/{{.Order.ID}}/approve">
      {{range $index, $row := .Rows}}
      <fieldset class="panel line">
        <legend>PDF page {{$row.Page}}</legend>
        <p class="source" dir="auto">{{$row.Source}}</p>
        {{if $row.Note}}<p class="note">{{trimPeriod $row.Note}}
          {{if $row.Candidates}} <span>Matches: {{range $i, $candidate := $row.Candidates}}{{if $i}}, {{end}}{{$candidate.SKU}}{{end}}</span>{{end}}
        </p>{{end}}
        <div class="fields">
          <label>SKU
            <select name="sku{{$index}}" required>
              <option value="">Select a product</option>
              {{range $.Catalog}}<option value="{{.SKU}}" {{if eq .SKU $row.Selection.SKU}}selected{{end}}>{{.Name}} · {{.SKU}}{{if .PiecesPerBox}} ({{.PiecesPerBox}}/box){{end}}</option>{{end}}
            </select>
          </label>
          <label>Quantity
            <input type="number" name="quantity{{$index}}" min="1" max="1000000" {{if gt $row.Selection.Quantity 0}}value="{{$row.Selection.Quantity}}"{{end}} required>
          </label>
          <label>Unit
            <select name="unit{{$index}}" required>
              <option value="">Select unit</option>
              <option value="ea" {{if eq $row.Selection.Unit "ea"}}selected{{end}}>Pieces</option>
              <option value="box" {{if eq $row.Selection.Unit "box"}}selected{{end}}>Boxes</option>
            </select>
          </label>
        </div>
      </fieldset>
      {{end}}
      <div class="actions approval">
        <label><input type="checkbox" name="checked" value="yes" required> I checked every row against the original PDF</label>
        <button>Approve order</button>
      </div>
    </form>
  </section>
  {{else if eq .Order.Status "approved"}}
  <section class="panel table-scroll" aria-label="Approved items">
    <table>
      <thead><tr><th scope="col">SKU</th><th scope="col">Quantity</th><th scope="col">Unit</th><th scope="col">Total pieces</th></tr></thead>
      <tbody>{{range .Order.ApprovedLines}}
        <tr><td>{{.SKU}}</td><td>{{.Quantity}}</td><td>{{if eq .Unit "box"}}Boxes{{else}}Pieces{{end}}</td><td>{{.TotalPieces}}</td></tr>
      {{end}}</tbody>
    </table>
  </section>
  {{else if eq .Order.Status "processing"}}
  <p>Reading the PDF · attempt {{.Order.Attempt}} of 3</p>
  {{else if eq .Order.Status "queued"}}
  <p>Waiting to read the PDF</p>
  {{end}}
</main>
</body></html>
{{end}}
`

const stylesheet = `:root {
  color-scheme: light;
  --canvas: #f5f6ef;
  --panel: #fffef9;
  --ink: #1d2722;
  --muted: #4a6053;
  --leaf: #254c36;
  --rule: #cbd6c8;
  --focus: #1f685f;
  font: 16px/1.55 system-ui, sans-serif;
  color: var(--ink);
  background: var(--canvas);
}
* { box-sizing: border-box; }
body { margin: 0; }
a { color: var(--leaf); text-underline-offset: .2em; }
a:hover { text-decoration-thickness: .14em; }
:focus-visible { outline: 3px solid var(--focus); outline-offset: 3px; }
.wrap { width: min(1050px, calc(100% - 3rem)); margin: 0 auto; }
main { padding: clamp(2rem, 6vw, 4rem) 0 3rem; }
.masthead { border-bottom: 1px solid var(--rule); background: var(--panel); }
.masthead-inner { min-height: 4.25rem; display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
.brand { color: var(--ink); font-size: 1.15rem; font-weight: 720; text-decoration: none; }
.subtle, p { color: var(--muted); }
h1, h2, p { margin: 0; }
h1 { margin-bottom: 1.65rem; font-size: clamp(2rem, 5vw, 3.2rem); letter-spacing: -.052em; line-height: 1.13; overflow-wrap: anywhere; }
h2 { font-size: 1.27rem; letter-spacing: -.02em; margin-bottom: .35rem; }
.panel { background: var(--panel); border: 1px solid var(--rule); border-radius: .6rem; }
.upload { display: flex; align-items: center; justify-content: space-between; gap: 1.5rem; flex-wrap: wrap; padding: 1.4rem; margin-bottom: 1.5rem; }
.upload form, .actions { display: flex; align-items: center; flex-wrap: wrap; gap: .75rem; }
button, .button, .secondary {
  display: inline-flex; align-items: center; justify-content: center; min-height: 2.75rem;
  padding: .5rem .88rem; border: 1px solid transparent; border-radius: .35rem;
  font: inherit; font-weight: 650; color: white; background: var(--leaf); text-decoration: none; cursor: pointer;
}
button:hover, .button:hover { background: #193a28; }
.secondary { background: transparent; color: var(--leaf); border-color: var(--rule); }
.secondary:hover { background: #e8eee1; }
input, select { font: inherit; color: var(--ink); max-width: 100%; }
input[type=file] { width: 17rem; min-height: 2.75rem; padding: .35rem 0; }
input::file-selector-button { font: inherit; border: 1px solid var(--rule); border-radius: .3rem; padding: .25rem .55rem; margin-right: .55rem; background: var(--panel); color: var(--leaf); }
.table-scroll { overflow-x: auto; }
table { width: 100%; border-collapse: collapse; text-align: left; }
th, td { padding: .85rem 1.25rem; border-bottom: 1px solid var(--rule); }
th { color: var(--muted); font-size: .9rem; }
tr:last-child td { border-bottom: 0; }
td:first-child { overflow-wrap: anywhere; }
.status { display: inline-block; white-space: nowrap; padding: .18rem .55rem; background: #e8eee5; color: #355342; border-radius: .3rem; font-size: .86rem; font-weight: 650; }
.status.ready, .note { color: #624406; background: #fff0cf; }
.status.approved { color: #234a34; background: #dcebdd; }
.status.failed, .error { color: #862c24; background: #fae7e4; }
.empty { padding: 1rem .1rem; }
.back { display: inline-block; margin-bottom: 1rem; }
.order-number { margin-bottom: .15rem; font-size: .92rem; }
.order-header { display: flex; gap: .75rem; justify-content: space-between; align-items: flex-start; }
.order-header h1 { margin-bottom: .65rem; }
main > .actions { margin-bottom: 1.65rem; }
.line { margin: 1rem 0; padding: .85rem 1.15rem 1.15rem; min-width: 0; }
legend { padding: 0 .4rem; color: var(--muted); font-size: .9rem; }
.source { font-weight: 680; color: var(--ink); overflow-wrap: anywhere; }
.note, .error { margin: .6rem 0 1rem; padding: .55rem .7rem; border-radius: .3rem; }
.fields { display: grid; grid-template-columns: minmax(0, 3fr) minmax(0, 1fr) minmax(0, 1fr); gap: .8rem; margin-top: .75rem; }
.fields label { display: grid; gap: .2rem; font-size: .88rem; color: var(--muted); }
.fields input, .fields select { width: 100%; min-height: 2.65rem; padding: .35rem .5rem; border: 1px solid #90a395; border-radius: .3rem; background: white; }
.approval { justify-content: flex-end; gap: .75rem 1rem; }
.approval label { display: flex; align-items: flex-start; gap: .5rem; }
@media (max-width: 610px) { .approval { flex-direction: column; align-items: stretch; } }
.approval input { accent-color: var(--leaf); }
.sr-only { position: absolute; width: 1px; height: 1px; padding: 0; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
@media (max-width: 610px) {
  .wrap { width: calc(100% - 1.5rem); }
  .order-header { flex-direction: column; margin-bottom: .6rem; }
  .fields { grid-template-columns: 1fr 1fr; }
  .fields label:first-child { grid-column: 1 / -1; }
  th, td { padding: .55rem .65rem; }
}
`
