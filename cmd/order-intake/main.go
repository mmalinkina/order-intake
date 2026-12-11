package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mmalinkina/order-intake/internal/intake"
)

const jobTimeout = 2 * time.Minute

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) < 2 || os.Args[1] == "-h" || os.Args[1] == "--help" {
		fmt.Println("Usage: order-intake evaluate [flags]")
		return
	}
	if os.Args[1] != "evaluate" {
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		os.Exit(1)
	}
	if err := evaluate(ctx, os.Args[2:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func env(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func engine(name, model string) (intake.Extractor, string, error) {
	switch name {
	case "rules":
		return intake.Rules{}, "Rules", nil
	case "ollama":
		endpoint := env("OLLAMA_URL", "http://127.0.0.1:11434")
		parsed, err := url.Parse(endpoint)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, "", errors.New("OLLAMA_URL must be an HTTP(S) base URL")
		}
		if model == "" {
			model = env("OLLAMA_MODEL", "qwen2.5:3b")
		}
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		return intake.Ollama{Client: client, BaseURL: endpoint, Model: model}, "Ollama · " + model, nil
	default:
		return nil, "", fmt.Errorf("unknown extraction engine %q (use rules or ollama)", name)
	}
}
