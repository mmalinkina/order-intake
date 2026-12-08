package intake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dslipak/pdf"
)

const (
	MaxDocumentBytes = 5 << 20
	MaxDocumentPages = 12
	MaxTextBytes     = 24000
)

var errUnreadable = errors.New("could not read PDF; upload an unencrypted PDF with selectable text")

func ReadPDF(ctx context.Context, data []byte) (pages []string, err error) {
	if len(data) > MaxDocumentBytes || !bytes.HasPrefix(data, []byte("%PDF-")) {
		return nil, errUnreadable
	}
	defer func() {
		if recover() != nil {
			pages, err = nil, errUnreadable
		}
	}()

	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errUnreadable
	}
	count := reader.NumPage()
	if count < 1 || count > MaxDocumentPages {
		return nil, fmt.Errorf("upload a PDF with between 1 and %d pages", MaxDocumentPages)
	}

	pages = make([]string, count)
	total := 0
	for index := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, err := reader.Page(index + 1).GetTextByRow()
		if err != nil {
			return nil, errUnreadable
		}
		var page strings.Builder
		for _, row := range rows {
			var segments []string
			for _, segment := range row.Content {
				if text := normalizeEvidence(segment.S); text != "" {
					segments = append(segments, text)
				}
			}
			if len(segments) > 0 {
				page.WriteString(strings.Join(segments, " "))
				page.WriteByte('\n')
			}
			if total+page.Len() > MaxTextBytes {
				return nil, fmt.Errorf("PDF text exceeds %d bytes; split the document", MaxTextBytes)
			}
		}
		pages[index] = page.String()
		total += page.Len()
	}
	if total == 0 {
		return nil, errors.New("PDF contains no selectable text")
	}
	return pages, nil
}

func normalizeEvidence(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
