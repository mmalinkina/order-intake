package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mmalinkina/order-intake/internal/intake"
)

type evalRun struct {
	Engine string `json:"engine"`
	intake.EvalReport
}

type replayReport struct {
	Runs    []evalRun               `json:"runs"`
	Changes []intake.DocumentChange `json:"changes,omitempty"`
}

func evaluate(ctx context.Context, args []string, out, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("evaluate", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	engineName := flags.String("engine", "rules", "rules, ollama or both")
	baselineModel := flags.String("baseline-model", "", "older Ollama model to compare with OLLAMA_MODEL")
	dataPath := flags.String("data", "demo/eval.json", "annotated evaluation dataset")
	jsonReport := flags.Bool("json", false, "write the evaluation report as JSON")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("evaluate takes flags only")
	}

	type engineConfig struct{ name, model string }
	engines := []engineConfig{{name: *engineName}}
	switch {
	case *baselineModel != "":
		if *engineName != "ollama" {
			return errors.New("-baseline-model requires -engine ollama")
		}
		engines = []engineConfig{{name: "ollama", model: *baselineModel}, {name: "ollama"}}
	case *engineName == "both":
		engines = []engineConfig{{name: "rules"}, {name: "ollama"}}
	}

	examples, err := readEvaluationData(ctx, *dataPath)
	if err != nil {
		return err
	}

	var report replayReport
	extractionErrors := 0
	for _, config := range engines {
		extractor, name, err := engine(config.name, config.model)
		if err != nil {
			return err
		}
		if len(engines) > 1 {
			fmt.Fprintf(diagnostics, "Evaluating %s on %d documents\n", name, len(examples))
		}
		result := intake.Evaluate(ctx, examples, extractor, intake.DemoCatalog(), jobTimeout)
		if err := ctx.Err(); err != nil {
			return err
		}
		report.Runs = append(report.Runs, evalRun{Engine: name, EvalReport: result})
		extractionErrors += result.Errors
	}

	if len(report.Runs) == 2 {
		report.Changes, err = intake.CompareEvaluations(report.Runs[0].EvalReport, report.Runs[1].EvalReport)
		if err != nil {
			return err
		}
	}
	if *jsonReport {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return fmt.Errorf("write evaluation report: %w", err)
		}
	} else {
		writeTextReport(out, diagnostics, report)
	}
	if extractionErrors > 0 {
		return fmt.Errorf("evaluation encountered %d extraction errors", extractionErrors)
	}
	return nil
}

func readEvaluationData(ctx context.Context, path string) ([]intake.Example, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read evaluation dataset: %w", err)
	}
	var examples []intake.Example
	if err := json.Unmarshal(data, &examples); err != nil {
		return nil, fmt.Errorf("decode evaluation dataset: %w", err)
	}
	if len(examples) == 0 {
		return nil, errors.New("evaluation dataset is empty")
	}

	ids := make(map[string]bool, len(examples))
	for index, example := range examples {
		if strings.TrimSpace(example.ID) == "" || ids[example.ID] {
			return nil, fmt.Errorf("evaluation example %d needs a unique non-empty id", index+1)
		}
		ids[example.ID] = true
		if example.PDF == "" && len(example.Pages) > 0 {
			continue
		}
		if example.PDF == "" || len(example.Pages) > 0 {
			return nil, fmt.Errorf("%s: supply either a PDF or extracted pages", example.ID)
		}

		file, err := os.Open(filepath.Join(filepath.Dir(path), example.PDF))
		if err != nil {
			return nil, fmt.Errorf("%s: open PDF: %w", example.ID, err)
		}
		pdf, err := io.ReadAll(io.LimitReader(file, intake.MaxDocumentBytes+1))
		file.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: read PDF: %w", example.ID, err)
		}
		pages, err := intake.ReadPDF(ctx, pdf)
		if err != nil {
			return nil, fmt.Errorf("%s: extract PDF: %w", example.ID, err)
		}
		examples[index].Pages = pages
	}
	return examples, nil
}

func writeTextReport(out, diagnostics io.Writer, report replayReport) {
	for _, run := range report.Runs {
		for _, document := range run.Documents {
			switch {
			case document.Error != "":
				fmt.Fprintf(diagnostics, "%s / %s: %s\n", run.Engine, document.ID, document.Error)
			case !document.Exact && len(report.Runs) == 1:
				fmt.Fprintf(diagnostics, "%s / %s: row count, evidence, quantity, unit or SKU mismatch\n", run.Engine, document.ID)
			}
		}
		fmt.Fprintf(out, "%s: %d/%d exact documents, %d/%d exact expected rows (%d predicted), %d wrong SKU suggestions, %d extraction errors, p95 %s\n",
			run.Engine, run.ExactCases, run.Cases, run.ExactLines, run.ExpectedLines,
			run.PredictedLines, run.WrongSuggestions, run.Errors, run.P95.Round(time.Microsecond))
	}
	if len(report.Runs) != 2 {
		return
	}
	fmt.Fprintf(out, "%d changed documents\n", len(report.Changes))
	for _, change := range report.Changes {
		fmt.Fprintf(out, "  %s (%s)\n", change.Before.ID, change.Status)
		writeRows(out, "expected", change.Before.Expected)
		writeRows(out, "baseline", change.Before.Actual)
		writeRows(out, "candidate", change.After.Actual)
	}
}

func writeRows(out io.Writer, label string, rows []intake.ExpectedLine) {
	fmt.Fprintf(out, "    %s:\n", label)
	if len(rows) == 0 {
		fmt.Fprintln(out, "      (empty)")
		return
	}
	for _, row := range rows {
		fmt.Fprintf(out, "      page %d, quantity %d %s, SKU %q — %s\n", row.Page, row.Quantity, row.Unit, row.SKU, row.Source)
	}
}
