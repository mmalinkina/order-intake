package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mmalinkina/order-intake/internal/intake"
	"github.com/mmalinkina/order-intake/internal/postgres"
	"github.com/mmalinkina/order-intake/internal/web"
)

const jobTimeout = 2 * time.Minute

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger, os.Args[1:]); err != nil {
		logger.Error("order-intake stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string) error {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "-h" || args[0] == "--help")) {
		fmt.Println("Usage: order-intake serve | order-intake evaluate [-engine rules|ollama|both] [-data demo/eval.json] [-baseline-model model] [-json]")
		return nil
	}
	switch args[0] {
	case "serve":
		if len(args) != 1 {
			return errors.New("serve accepts configuration through environment variables")
		}
		return serve(ctx, logger)
	case "evaluate":
		return evaluate(ctx, args[1:], os.Stdout, os.Stderr)
	default:
		return fmt.Errorf("unknown command %q; run order-intake --help", args[0])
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

func serve(ctx context.Context, logger *slog.Logger) error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("set DATABASE_URL to a PostgreSQL connection URL")
	}
	mode := env("EXTRACTOR", "rules")
	extractor, name, err := engine(mode, "")
	if err != nil {
		return err
	}

	var model *intake.ModelLimits
	if mode == "ollama" {
		budget, err := strconv.ParseInt(env("MODEL_BUDGET_MICROS", "0"), 10, 64)
		if err != nil || budget < 0 {
			return errors.New("MODEL_BUDGET_MICROS must be a non-negative integer")
		}
		cost, err := strconv.ParseInt(env("MODEL_CALL_COST_MICROS", "0"), 10, 64)
		if err != nil || cost < 0 {
			return errors.New("MODEL_CALL_COST_MICROS must be a non-negative integer")
		}
		timeout, err := time.ParseDuration(env("MODEL_TIMEOUT", "15s"))
		if err != nil || timeout <= 0 || timeout >= jobTimeout {
			return errors.New("MODEL_TIMEOUT must be positive and shorter than the job timeout")
		}
		model = &intake.ModelLimits{BudgetMicros: budget, CallCostMicros: cost, Timeout: timeout}
	}

	startCtx, cancelStart := context.WithTimeout(ctx, 10*time.Second)
	defer cancelStart()
	pool, err := pgxpool.New(startCtx, dsn)
	if err != nil {
		return fmt.Errorf("configure PostgreSQL: %w", err)
	}
	defer pool.Close()
	store := &postgres.Store{Pool: pool}
	if err := store.Migrate(startCtx); err != nil {
		return fmt.Errorf("initialize PostgreSQL: %w", err)
	}

	srv := &http.Server{
		Addr:              env("HTTP_ADDR", "127.0.0.1:8080"),
		Handler:           web.New(store, intake.DemoCatalog(), logger, pool.Ping),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       time.Minute,
	}

	workerCtx, cancelWorker := context.WithCancel(ctx)
	defer cancelWorker()
	worker := intake.Worker{Queue: store, Extractor: extractor, Logger: logger, Timeout: jobTimeout, Model: model}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx)
	}()

	serverDone := make(chan error, 1)
	go func() {
		serverDone <- srv.ListenAndServe()
	}()
	logger.Info("Order Intake ready", "address", srv.Addr, "engine", name)
	select {
	case err = <-serverDone:
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = srv.Shutdown(shutdownCtx)
		if err != nil {
			srv.Close()
		}
	}
	cancelWorker()
	<-workerDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
