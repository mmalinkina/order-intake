package intake

import (
	"encoding/csv"
	"io"
	"strconv"
)

func WriteCSV(w io.Writer, orderID int64, lines []ApprovedLine) error {
	rows := [][]string{{"order_id", "sku", "quantity", "unit", "total_pieces"}}
	for _, line := range lines {
		rows = append(rows, []string{
			strconv.FormatInt(orderID, 10), line.SKU, strconv.Itoa(line.Quantity), line.Unit, strconv.Itoa(line.TotalPieces),
		})
	}
	return csv.NewWriter(w).WriteAll(rows)
}
