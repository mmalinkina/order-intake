package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mmalinkina/order-intake/internal/intake"
)

type repository interface {
	Enqueue(context.Context, string, []byte) (int64, error)
	Get(context.Context, int64) (intake.Order, error)
	List(context.Context) ([]intake.Order, error)
	Original(context.Context, int64) (string, []byte, error)
	Approve(context.Context, int64, []intake.ApprovedLine) error
}

type server struct {
	repo    repository
	catalog intake.Catalog
	logger  *slog.Logger
}

type formRow struct {
	intake.Review
	Selection intake.Decision
}

type view struct {
	Order   *intake.Order
	Orders  []intake.Order
	Rows    []formRow
	Catalog intake.Catalog
	Error   string
}

var pages = template.Must(template.New("pages").Funcs(template.FuncMap{
	"trimPeriod": func(value string) string { return strings.TrimSuffix(value, ".") },
	"status": func(status intake.Status) string {
		if status == intake.Ready {
			return "Needs review"
		}
		return strings.ToUpper(string(status[:1])) + string(status[1:])
	},
}).Parse(pageHTML))

func New(repo repository, catalog intake.Catalog, logger *slog.Logger, ping func(context.Context) error) http.Handler {
	s := server{repo: repo, catalog: catalog, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /styles.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		io.WriteString(w, stylesheet)
	})
	mux.HandleFunc("POST /orders", s.upload)
	mux.HandleFunc("GET /orders/{id}", s.detail)
	mux.HandleFunc("POST /orders/{id}/approve", s.approve)
	mux.HandleFunc("GET /orders/{id}/original.pdf", s.original)
	mux.HandleFunc("GET /orders/{id}/export.csv", s.export)
	root := http.NewServeMux()
	root.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()

		if err := ping(ctx); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	root.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if !localHost(r.Host) {
			http.Error(w, "Open Order Intake on localhost", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && !sameOrigin(r) {
			http.Error(w, "Submit the form from the Order Intake page", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return root
}

func localHost(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	raw := r.Header.Get("Origin")
	if raw == "" {
		return true
	}
	origin, err := url.Parse(raw)
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return err == nil && origin.Scheme == scheme && strings.EqualFold(origin.Host, r.Host)
}

func (s server) render(w http.ResponseWriter, status int, name string, data view) {
	var body bytes.Buffer
	if err := pages.ExecuteTemplate(&body, name, data); err != nil {
		s.respondError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(body.Bytes())
}

func (s server) respondError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, intake.ErrNotFound):
		http.Error(w, "Order not found", http.StatusNotFound)
	case errors.Is(err, intake.ErrConflict):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		s.logger.Error("HTTP request failed", "error", err)
		http.Error(w, "The order service could not complete this request", http.StatusInternalServerError)
	}
}

func (s server) home(w http.ResponseWriter, r *http.Request) {
	s.renderHome(w, r, http.StatusOK, "")
}

func (s server) renderHome(w http.ResponseWriter, r *http.Request, status int, message string) {
	orders, err := s.repo.List(r.Context())
	if err != nil {
		s.respondError(w, err)
		return
	}
	s.render(w, status, "home", view{Orders: orders, Error: message})
}

func (s server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, intake.MaxDocumentBytes+(32<<10))
	if err := r.ParseMultipartForm(intake.MaxDocumentBytes); err != nil {
		s.renderHome(w, r, http.StatusBadRequest, "Choose a PDF up to 5 MB.")
		return
	}
	defer r.MultipartForm.RemoveAll()

	if len(r.MultipartForm.File["pdf"]) != 1 {
		s.renderHome(w, r, http.StatusBadRequest, "Choose one PDF to upload.")
		return
	}
	file, header, err := r.FormFile("pdf")
	if err != nil {
		s.renderHome(w, r, http.StatusBadRequest, "The uploaded file could not be opened.")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, intake.MaxDocumentBytes+1))
	if err != nil || len(data) > intake.MaxDocumentBytes || !bytes.HasPrefix(data, []byte("%PDF-")) {
		s.renderHome(w, r, http.StatusBadRequest, "Choose a valid PDF up to 5 MB.")
		return
	}
	filename := path.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	filename = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, filename))
	if filename == "" || filename == "." || len(filename) > 160 {
		filename = "purchase-order.pdf"
	}
	id, err := s.repo.Enqueue(r.Context(), filename, data)
	if err != nil {
		s.respondError(w, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/orders/%d", id), http.StatusSeeOther)
}

func orderID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, intake.ErrNotFound
	}
	return id, nil
}

func (s server) loadOrder(w http.ResponseWriter, r *http.Request) (intake.Order, bool) {
	id, err := orderID(r)
	if err != nil {
		s.respondError(w, err)
		return intake.Order{}, false
	}
	order, err := s.repo.Get(r.Context(), id)
	if err != nil {
		s.respondError(w, err)
	}
	return order, err == nil
}

func (s server) detail(w http.ResponseWriter, r *http.Request) {
	order, ok := s.loadOrder(w, r)
	if ok {
		s.render(w, http.StatusOK, "order", view{Order: &order, Rows: s.formRows(order), Catalog: s.catalog})
	}
}

func (s server) formRows(order intake.Order) []formRow {
	if order.Status != intake.Ready {
		return nil
	}
	rows := make([]formRow, len(order.Lines))
	for index, line := range order.Lines {
		review := s.catalog.Review(line)
		rows[index] = formRow{Review: review, Selection: intake.Decision{
			SKU: review.SuggestedSKU, Quantity: line.Quantity, Unit: intake.NormalizeUnit(line.Unit),
		}}
	}
	return rows
}

func (s server) approve(w http.ResponseWriter, r *http.Request) {
	order, ok := s.loadOrder(w, r)
	if !ok {
		return
	}
	if order.Status != intake.Ready {
		s.respondError(w, intake.ErrConflict)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid review form", http.StatusBadRequest)
		return
	}

	rows := s.formRows(order)
	approved := make([]intake.ApprovedLine, len(rows))
	var message string
	for index := range rows {
		key := strconv.Itoa(index)
		quantity, _ := strconv.Atoi(r.PostForm.Get("quantity" + key))
		selection := intake.Decision{
			SKU: r.PostForm.Get("sku" + key), Quantity: quantity, Unit: r.PostForm.Get("unit" + key),
		}
		rows[index].Selection = selection
		saved, err := s.catalog.Resolve(selection)
		if err != nil && message == "" {
			message = fmt.Sprintf("Line %d: %s.", index+1, err)
		}
		approved[index] = saved
	}

	if message == "" && r.PostForm.Get("checked") != "yes" {
		message = "Confirm that you checked every row against the original PDF."
	}
	if message != "" {
		s.render(w, http.StatusUnprocessableEntity, "order", view{Order: &order, Rows: rows, Catalog: s.catalog, Error: message})
		return
	}
	if err := s.repo.Approve(r.Context(), order.ID, approved); err != nil {
		s.respondError(w, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/orders/%d", order.ID), http.StatusSeeOther)
}

func (s server) original(w http.ResponseWriter, r *http.Request) {
	id, err := orderID(r)
	if err != nil {
		s.respondError(w, err)
		return
	}
	name, data, err := s.repo.Original(r.Context(), id)
	if err != nil {
		s.respondError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Write(data)
}

func (s server) export(w http.ResponseWriter, r *http.Request) {
	order, ok := s.loadOrder(w, r)
	if !ok {
		return
	}
	if order.Status != intake.Approved {
		http.Error(w, "Approve the order before exporting", http.StatusConflict)
		return
	}
	var body bytes.Buffer
	if err := intake.WriteCSV(&body, order.ID, order.ApprovedLines); err != nil {
		s.respondError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=order-%d.csv", order.ID))
	w.Write(body.Bytes())
}
