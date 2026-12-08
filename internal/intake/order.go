package intake

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	MaxLines    = 50
	MaxQuantity = 1000000
)

type Line struct {
	Page     int    `json:"page"`
	Source   string `json:"source"`
	Item     string `json:"item"`
	Quantity int    `json:"quantity"`
	Unit     string `json:"unit"`
}

type Product struct {
	SKU          string
	Name         string
	Aliases      []string
	PiecesPerBox int
}

type Catalog []Product

type Review struct {
	Line
	Candidates   []Product
	SuggestedSKU string
	Note         string
}

type Decision struct {
	SKU      string
	Quantity int
	Unit     string
}

type ApprovedLine struct {
	Decision
	TotalPieces int
}

func DemoCatalog() Catalog {
	return Catalog{
		{"BOLT-M8-30-ZN", "Zinc-plated bolt M8×30", []string{"zinc bolt m8x30", "bolt m8x30", "hex bolt m8x30", "болт м8x30", "болт оцинкованный м8x30", "болт м8x30 оцинкованный"}, 50},
		{"BOLT-M8-30-A2", "Stainless steel bolt M8×30", []string{"stainless bolt m8x30", "bolt m8x30", "hex bolt m8x30", "болт м8x30", "болт нержавеющий м8x30", "болт м8x30 нерж"}, 0},
		{"BOLT-M10-40-ZN", "Zinc-plated bolt M10×40", []string{"zinc bolt m10x40", "bolt m10x40", "болт м10x40", "болт оцинкованный м10x40"}, 25},
		{"WASHER-M8-ZN", "Flat washer M8", []string{"washer m8", "шайба м8", "шайба плоская м8"}, 200},
		{"NUT-M8-ZN", "Hex nut M8", []string{"nut m8", "hex nut m8", "гайка м8", "гайка шестигранная м8"}, 100},
		{"SCREW-M5-20-ZN", "Machine screw M5×20", []string{"screw m5x20", "machine screw m5x20", "винт м5x20", "винт оцинкованный м5x20"}, 100},
	}
}

var dimensions = regexp.MustCompile(`([mм])([0-9]+)(?:\s*[xх×]\s*([0-9]+))?`)

func normalizeItem(value string) string {
	value = strings.ToLower(strings.Join(strings.Fields(value), " "))
	return dimensions.ReplaceAllStringFunc(value, func(dimension string) string {
		parts := dimensions.FindStringSubmatch(dimension)
		if parts[3] == "" {
			return "m" + parts[2]
		}
		return "m" + parts[2] + "x" + parts[3]
	})
}

func NormalizeUnit(value string) string {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(value), ".")) {
	case "ea", "each", "piece", "pieces", "pc", "pcs", "шт", "штука", "штуки", "штук":
		return "ea"
	case "box", "boxes", "кор", "коробка", "коробки", "коробок", "коробку":
		return "box"
	default:
		return ""
	}
}

func (c Catalog) Review(line Line) Review {
	review := Review{Line: line}
	item := normalizeItem(line.Item)
	for _, product := range c {
		if strings.EqualFold(line.Item, product.SKU) || normalizeItem(product.Name) == item {
			review.Candidates = append(review.Candidates, product)
			continue
		}
		for _, alias := range product.Aliases {
			if normalizeItem(alias) == item {
				review.Candidates = append(review.Candidates, product)
				break
			}
		}
	}

	switch len(review.Candidates) {
	case 0:
		review.Note = "No exact catalogue match. Select a product after checking the PDF."
	case 1:
		review.SuggestedSKU = review.Candidates[0].SKU
		_, err := c.Resolve(Decision{review.SuggestedSKU, line.Quantity, line.Unit})
		if err != nil {
			review.Note = err.Error()
		}
	default:
		review.Note = "Several products match. Check the original description before selecting a SKU."
	}
	return review
}

func (c Catalog) Resolve(decision Decision) (ApprovedLine, error) {
	if decision.Quantity < 1 || decision.Quantity > MaxQuantity {
		return ApprovedLine{}, fmt.Errorf("enter a whole quantity between 1 and %d", MaxQuantity)
	}

	decision.Unit = NormalizeUnit(decision.Unit)
	if decision.Unit == "" {
		return ApprovedLine{}, fmt.Errorf("select pieces or boxes")
	}

	for _, product := range c {
		if decision.SKU != product.SKU {
			continue
		}
		total := decision.Quantity
		if decision.Unit == "box" {
			if product.PiecesPerBox < 1 {
				return ApprovedLine{}, fmt.Errorf("box size is undefined for %s; verify the total and enter pieces", product.SKU)
			}
			total *= product.PiecesPerBox
		}
		return ApprovedLine{Decision: decision, TotalPieces: total}, nil
	}
	return ApprovedLine{}, fmt.Errorf("select a SKU from the catalogue")
}
