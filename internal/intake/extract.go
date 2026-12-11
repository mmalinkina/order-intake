package intake

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var ErrNoLines = errors.New("no order lines found; check the PDF format and extraction mode")

type Extractor interface {
	Extract(ctx context.Context, pages []string) ([]Line, error)
}

type Rules struct{}

var orderLine = regexp.MustCompile(`^(.+?)\s*(?:\s[-–—]\s|:\s*)\s*([0-9]+)\s+([\pL.]+)\s*$`)

func (Rules) Extract(_ context.Context, pages []string) ([]Line, error) {
	var result []Line
	for index, page := range pages {
		for source := range strings.SplitSeq(page, "\n") {
			source = strings.TrimSpace(source)
			parts := orderLine.FindStringSubmatch(source)
			if parts == nil || NormalizeUnit(parts[3]) == "" {
				continue
			}
			quantity, _ := strconv.Atoi(parts[2])
			result = append(result, Line{
				Page: index + 1, Source: source, Item: parts[1], Quantity: quantity, Unit: parts[3],
			})
		}
	}
	return result, ValidateEvidence(pages, result)
}

func ValidateEvidence(pages []string, lines []Line) error {
	if len(lines) == 0 {
		return ErrNoLines
	}
	if len(lines) > MaxLines {
		return fmt.Errorf("document contains more than %d order lines", MaxLines)
	}

	type location struct {
		page int
		text string
	}
	counts := make(map[location]int)
	for index, page := range pages {
		for row := range strings.SplitSeq(page, "\n") {
			counts[location{index + 1, normalizeEvidence(row)}]++
		}
	}
	for index, line := range lines {
		source := location{line.Page, normalizeEvidence(line.Source)}
		if source.text == "" || counts[source] == 0 {
			return fmt.Errorf("line %d has missing, repeated or unverified PDF evidence", index+1)
		}
		counts[source]--
		if strings.TrimSpace(line.Item) == "" || !strings.Contains(normalizeItem(line.Source), normalizeItem(line.Item)) {
			return fmt.Errorf("line %d item is absent from the source row", index+1)
		}
	}
	return nil
}
