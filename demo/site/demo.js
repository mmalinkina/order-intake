"use strict";

const upload = document.querySelector("#upload");
const pdf = document.querySelector("#pdf");
const sample = document.querySelector("#sample");
const status = document.querySelector("#status");
const review = document.querySelector("#review");
const rows = document.querySelector("#rows");
const original = document.querySelector("#original");
const approval = document.querySelector("#approval");
const exportStatus = document.querySelector("#export-status");
const controls = document.querySelectorAll("button");
let worker;

function runInWorker(request, transfer = []) {
  worker ??= new Worker("worker.js");
  return new Promise((resolve, reject) => {
    const timeout = setTimeout(() => {
      worker.terminate();
      worker = undefined;
      reject(new Error("Processing timed out. Try again with a smaller PDF"));
    }, 20000);

    worker.onmessage = ({ data }) => {
      clearTimeout(timeout);
      if (data.error) reject(new Error(data.error));
      else resolve(data.data);
    };
    worker.onerror = () => {
      clearTimeout(timeout);
      worker.terminate();
      worker = undefined;
      reject(new Error("The demo engine stopped. Try again"));
    };
    worker.postMessage(request, transfer);
  });
}

function field(title, control) {
  const label = document.createElement("label");
  label.append(title, control);
  return label;
}

function renderRow(row, catalog) {
  const visible = document.createElement("fieldset");
  const legend = document.createElement("legend");
  legend.textContent = `Page ${row.page}`;
  const evidence = document.createElement("blockquote");
  evidence.textContent = row.source;
  visible.append(legend, evidence);
  if (row.Note) {
    const note = document.createElement("p");
    note.textContent = row.Note;
    visible.append(note);
  }

  const sku = document.createElement("select");
  sku.required = true;
  sku.append(new Option("Choose a SKU", ""));
  const candidates = new Set((row.Candidates ?? []).map((product) => product.SKU));
  const suggested = document.createElement("optgroup");
  suggested.label = "Catalogue matches";
  const other = document.createElement("optgroup");
  other.label = "Other products";
  for (const product of catalog) {
    const group = candidates.has(product.SKU) ? suggested : other;
    group.append(new Option(`${product.SKU} · ${product.Name}`, product.SKU));
  }
  if (suggested.children.length) sku.append(suggested);
  if (other.children.length) sku.append(other);
  sku.value = row.SuggestedSKU;

  const quantity = document.createElement("input");
  quantity.type = "number";
  quantity.required = true;
  quantity.min = "1";
  quantity.value = row.quantity;

  const unit = document.createElement("select");
  unit.required = true;
  unit.append(new Option("Choose a unit", ""), new Option("Pieces", "ea"), new Option("Boxes", "box"));
  unit.value = row.unit;

  const fields = document.createElement("div");
  fields.className = "fields";
  fields.append(field("Product", sku), field("Quantity", quantity), field("Unit", unit));
  visible.append(fields);
  return visible;
}

async function withBusy(message, pending, action) {
  for (const control of controls) control.disabled = true;
  message.textContent = pending;
  try {
    await action();
  } catch (error) {
    message.textContent = error.message;
  } finally {
    for (const control of controls) control.disabled = false;
  }
}

function extract(getFile) {
  return withBusy(status, "Reading PDF…", async () => {
    const file = await getFile();
    if (file.size > 5 * 1024 * 1024) throw new Error("Choose a PDF up to 5 MB");
    const buffer = await file.arrayBuffer();
    const result = await runInWorker({ file: buffer }, [buffer]);
    const reviewedRows = result.Rows.map((row) => renderRow(row, result.Catalog));
    const source = URL.createObjectURL(new Blob([file], { type: "application/pdf" }));
    if (original.href) URL.revokeObjectURL(original.href);
    original.href = source;
    original.textContent = `Open source PDF · ${file.name ?? "purchase-order.pdf"}`;
    approval.reset();
    rows.replaceChildren(...reviewedRows);
    exportStatus.textContent = "";
    status.textContent = `${result.Rows.length} rows extracted`;
    review.hidden = false;
  });
}

upload.addEventListener("submit", (event) => {
  event.preventDefault();
  extract(() => pdf.files[0]);
});

sample.addEventListener("click", () => {
  pdf.value = "";
  extract(async () => {
    const response = await fetch("purchase-order.pdf");
    if (!response.ok) throw new Error("Could not load the sample PDF");
    return response.blob();
  });
});

approval.addEventListener("submit", (event) => {
  event.preventDefault();
  withBusy(exportStatus, "Validating rows…", async () => {
    const decisions = [...rows.children].map((row) => {
      const [sku, quantity, unit] = row.querySelectorAll("select, input");
      return { SKU: sku.value, Quantity: quantity.valueAsNumber, Unit: unit.value };
    });
    const csv = await runInWorker({ decisions });
    const link = document.createElement("a");
    link.href = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
    link.download = "order-1.csv";
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    exportStatus.textContent = "CSV ready";
  });
});
