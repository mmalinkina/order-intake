const { readFile } = require("node:fs/promises");
const path = require("node:path");
const { expect, test } = require("@playwright/test");

const sample = path.join(__dirname, "..", "purchase-order.pdf");

test("downloads the bilingual sample and exports the reviewed order", async ({ page }) => {
  await page.goto("/");
  const [pdf] = await Promise.all([
    page.waitForEvent("download"),
    page.getByRole("link", { name: "Download sample" }).click(),
  ]);
  expect(await readFile(await pdf.path())).toEqual(await readFile(sample));

  await page.getByRole("button", { name: "Use sample PDF" }).click();
  await expect(page.getByText("4 rows extracted")).toBeVisible();

  const bolt = page.locator("fieldset").filter({ hasText: "Болт М8×30" });
  const product = bolt.getByRole("combobox", { name: "Product" });
  await expect(product).toHaveValue("");
  await product.selectOption("BOLT-M8-30-ZN");
  await page.getByRole("checkbox").check();

  const [csv] = await Promise.all([
    page.waitForEvent("download"),
    page.getByRole("button", { name: "Approve & export CSV" }).click(),
  ]);
  expect((await readFile(await csv.path(), "utf8")).trimEnd().split("\n")).toEqual([
    "order_id,sku,quantity,unit,total_pieces",
    "1,BOLT-M8-30-ZN,2,box,100",
    "1,WASHER-M8-ZN,12,ea,12",
    "1,BOLT-M8-30-ZN,2,box,100",
    "1,NUT-M8-ZN,40,ea,40",
  ]);
});

test("keeps edits after a failed upload and resets them for the next order", async ({ page }) => {
  await page.goto("/");
  const input = page.getByLabel("PDF file");
  const extract = page.getByRole("button", { name: "Extract rows" });
  await input.setInputFiles(sample);
  await extract.click();
  await expect(page.getByText("4 rows extracted")).toBeVisible();

  const quantity = page.getByRole("spinbutton").first();
  await quantity.fill("3");
  const original = page.getByRole("link", { name: /Open source PDF/ });
  const source = await original.getAttribute("href");

  await input.setInputFiles({
    name: "broken.pdf",
    mimeType: "application/pdf",
    buffer: Buffer.from("broken"),
  });
  await extract.click();
  await expect(page.getByText(/could not read PDF/)).toBeVisible();
  await expect(quantity).toHaveValue("3");
  await expect(original).toHaveAttribute("href", source);

  await input.setInputFiles(sample);
  await extract.click();
  await expect(page.getByText("4 rows extracted")).toBeVisible();
  await expect(quantity).toHaveValue("2");
  await expect(original).not.toHaveAttribute("href", source);
});
