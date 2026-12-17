package intake

import (
	"context"
	"strings"
	"testing"
)

func TestAmbiguousItemRequiresSelection(t *testing.T) {
	catalog := DemoCatalog()
	line := Line{Page: 1, Source: "Болт М8×30 — 2 коробки", Item: "Болт М8×30", Quantity: 2, Unit: "коробки"}

	review := catalog.Review(line)
	if review.SuggestedSKU != "" || len(review.Candidates) != 2 {
		t.Fatalf("ambiguous item was not flagged: %+v", review)
	}
	got, err := catalog.Resolve(Decision{SKU: "BOLT-M8-30-ZN", Quantity: 2, Unit: "box"})
	if err != nil || got.TotalPieces != 100 {
		t.Fatalf("resolve = %+v, %v; want 100 pieces", got, err)
	}
	if _, err := catalog.Resolve(Decision{SKU: "BOLT-M8-30-A2", Quantity: 2, Unit: "box"}); err == nil {
		t.Fatal("approved a product without a defined box size")
	}
}

func TestEvidenceMustComeFromClaimedPage(t *testing.T) {
	pages := []string{"Purchase order", "Zinc bolt M8x30 - 2 boxes"}
	genuine := Line{Page: 2, Source: pages[1], Item: "Zinc bolt M8x30", Quantity: 2, Unit: "box"}
	if err := ValidateEvidence(pages, []Line{genuine}); err != nil {
		t.Fatal(err)
	}
	wrongPage := genuine
	wrongPage.Page = 1
	inventedItem := genuine
	inventedItem.Item = "stainless washer"
	if ValidateEvidence(pages, []Line{wrongPage}) == nil ||
		ValidateEvidence(pages, []Line{inventedItem}) == nil ||
		ValidateEvidence(pages, []Line{genuine, genuine}) == nil {
		t.Fatal("accepted unsupported or repeated evidence")
	}
}

func TestRulesReadBilingualOrderAndPreserveSource(t *testing.T) {
	pages := []string{"Reference 2300\nБолт оцинкованный М8×30 — 2 коробки\n", "Washer M8 - 12 pcs"}
	lines, err := (Rules{}).Extract(context.Background(), pages)
	if err != nil || len(lines) != 2 {
		t.Fatalf("extract = %+v, %v", lines, err)
	}
	if lines[0].Quantity != 2 || NormalizeUnit(lines[0].Unit) != "box" ||
		lines[1].Page != 2 || !strings.Contains(lines[1].Source, "12 pcs") {
		t.Fatalf("incorrect lines: %+v", lines)
	}
}

func TestEvidenceAllowsIdenticalSourceRowsThatOccurTwice(t *testing.T) {
	source := "Washer M8 - 12 pcs"
	pages := []string{source + "\n" + source}
	line := Line{Page: 1, Source: source, Item: "Washer M8", Quantity: 12, Unit: "pcs"}
	if err := ValidateEvidence(pages, []Line{line, line}); err != nil {
		t.Fatalf("rejected two genuine rows: %v", err)
	}
	if err := ValidateEvidence(pages, []Line{line, line, line}); err == nil {
		t.Fatal("accepted more extracted rows than occurred on the page")
	}
}
