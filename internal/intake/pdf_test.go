package intake

import (
	"os"
	"strings"
	"testing"
)

func TestReadPDFPreservesBilingualRowsAndPageNumbers(t *testing.T) {
	file, err := os.ReadFile("../../demo/purchase-order.pdf")
	if err != nil {
		t.Fatal(err)
	}
	pages, err := ReadPDF(t.Context(), file)
	if err != nil || len(pages) != 2 {
		t.Fatalf("read PDF = %q, %v", pages, err)
	}
	if !strings.Contains(pages[0], "Zinc bolt M8x30 - 2 boxes\nWasher M8 - 12 pcs") ||
		!strings.Contains(pages[1], "Болт М8×30 — 2 коробки\nГайка М8 — 40 штук") {
		t.Fatalf("PDF text was corrupted: %q", pages)
	}
}

func TestReadPDFRejectsMalformedDocument(t *testing.T) {
	if _, err := ReadPDF(t.Context(), []byte("%PDF-1.7\nmalformed")); err == nil {
		t.Fatal("accepted a malformed PDF")
	}
}
