package intake

import (
	"errors"
	"strings"
	"testing"
)

func TestWriteCSVUsesApprovedQuantityAndPieceCount(t *testing.T) {
	lines := []ApprovedLine{
		{Decision: Decision{SKU: "BOLT-M8-30-ZN", Quantity: 2, Unit: "box"}, TotalPieces: 100},
		{Decision: Decision{SKU: "WASHER-M8-ZN", Quantity: 12, Unit: "ea"}, TotalPieces: 12},
	}
	var csv strings.Builder
	if err := WriteCSV(&csv, 42, lines); err != nil {
		t.Fatal(err)
	}
	want := "order_id,sku,quantity,unit,total_pieces\n42,BOLT-M8-30-ZN,2,box,100\n42,WASHER-M8-ZN,12,ea,12\n"
	if csv.String() != want {
		t.Fatalf("CSV = %q, want %q", csv.String(), want)
	}
}

type failingCSVWriter struct{ err error }

func (w failingCSVWriter) Write([]byte) (int, error) { return 0, w.err }

func TestWriteCSVReportsOutputFailure(t *testing.T) {
	outputError := errors.New("destination closed")
	if err := WriteCSV(failingCSVWriter{outputError}, 42, nil); !errors.Is(err, outputError) {
		t.Fatalf("WriteCSV returned %v, want %v", err, outputError)
	}
}
