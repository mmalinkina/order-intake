package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"syscall/js"

	"github.com/mmalinkina/order-intake/internal/intake"
)

func main() {
	catalog := intake.DemoCatalog()
	extract := js.FuncOf(func(_ js.Value, args []js.Value) any {
		file := args[0]
		size := file.Get("byteLength").Int()
		if size > intake.MaxDocumentBytes {
			return response(nil, fmt.Errorf("choose a PDF up to 5 MB"))
		}
		data := make([]byte, size)
		js.CopyBytesToGo(data, file)
		ctx := context.Background()
		pages, err := intake.ReadPDF(ctx, data)
		if err != nil {
			return response(nil, err)
		}
		lines, err := (intake.Rules{}).Extract(ctx, pages)
		if err != nil {
			return response(nil, err)
		}
		reviews := make([]intake.Review, len(lines))
		for i, line := range lines {
			reviews[i] = catalog.Review(line)
			reviews[i].Unit = intake.NormalizeUnit(line.Unit)
		}
		return response(struct {
			Rows    []intake.Review
			Catalog []intake.Product
		}{reviews, catalog}, nil)
	})
	export := js.FuncOf(func(_ js.Value, args []js.Value) any {
		var decisions []intake.Decision
		if err := json.Unmarshal([]byte(args[0].String()), &decisions); err != nil ||
			len(decisions) == 0 || len(decisions) > intake.MaxLines {
			return response(nil, fmt.Errorf("invalid review form"))
		}
		lines := make([]intake.ApprovedLine, len(decisions))
		for i, decision := range decisions {
			line, err := catalog.Resolve(decision)
			if err != nil {
				return response(nil, fmt.Errorf("row %d: %w", i+1, err))
			}
			lines[i] = line
		}
		var csv strings.Builder
		if err := intake.WriteCSV(&csv, 1, lines); err != nil {
			return response(nil, err)
		}
		return response(csv.String(), nil)
	})
	js.Global().Set("extractOrder", extract)
	js.Global().Set("exportOrder", export)
	select {}
}

func response(value any, err error) string {
	result := struct {
		Data  any    `json:"data,omitempty"`
		Error string `json:"error,omitempty"`
	}{Data: value}
	if err != nil {
		result.Error = err.Error()
	}
	data, err := json.Marshal(result)
	if err != nil {
		return `{"error":"Could not encode the result"}`
	}
	return string(data)
}
