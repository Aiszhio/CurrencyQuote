package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"currencyquote/internal/quote"
)

// fakeService - подменяет бизнес-сервис для проверки HTTP без PostgreSQL
type fakeService struct {
	key string
	err error
	op  quote.Operation
}

// Update - запоминает входящий ключ и возвращает настроенную операцию
func (s *fakeService) Update(_ context.Context, _, key string) (quote.Operation, error) {
	s.key = key

	return s.op, s.err
}

// ByID - возвращает настроенный результат поиска операции
func (s *fakeService) ByID(context.Context, string) (quote.Operation, error) {
	return s.op, s.err
}

// ByPair - возвращает настроенный последний результат пары
func (s *fakeService) ByPair(context.Context, string) (quote.Operation, error) {
	return s.op, s.err
}

// TestGatewayConventions - проверяет сгенерированные обработчики, заголовки, HTTP-статусы и точность JSON
func TestGatewayConventions(t *testing.T) {
	now := time.Now().UTC()
	s := &fakeService{
		op: quote.Operation{
			ID:           "497c0494-13ec-469b-a7bb-f23b01d142a6",
			Pair:         "EUR/MXN",
			Status:       "succeeded",
			CreatedAt:    now,
			Price:        "20.123456789012345678",
			ProviderDate: "2026-01-02",
			UpdatedAt:    &now,
		},
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	quotes := NewQuotes(s, log)
	gateway, err := NewGateway(context.Background(), quotes, 256, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/update", strings.NewReader(`{"pair":"EUR/MXN"}`))
	req.Header.Set("Idempotency-Key", "client-key")
	req.Header.Set("Grpc-Metadata-Idempotency-Key", "spoofed")
	w := httptest.NewRecorder()
	gateway.ServeHTTP(w, req)

	if w.Code != 202 || w.Header().Get("Location") != "/by-id?id="+s.op.ID || s.key != "client-key" {
		t.Fatalf("response %d %v, key %q, body %s", w.Code, w.Header(), s.key, w.Body.String())
	}

	if !strings.Contains(w.Body.String(), `"price":"20.123456789012345678"`) {
		t.Fatalf("JSON precision: %s", w.Body.String())
	}

	if !strings.Contains(w.Body.String(), `"provider_date"`) {
		t.Fatal("JSON field names must match OpenAPI")
	}

	for _, test := range []struct {
		err  error
		code int
	}{
		{quote.ErrInvalid, 400},
		{quote.ErrNotFound, 404},
		{quote.ErrConflict, 409},
		{errors.New("database details must be hidden"), 503},
	} {
		s.err = test.err
		w = httptest.NewRecorder()
		gateway.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/by-id?id="+s.op.ID, nil))

		if w.Code != test.code {
			t.Errorf("%v: got %d body %s", test.err, w.Code, w.Body.String())
		}

		if strings.Contains(w.Body.String(), "database details") {
			t.Fatal("internal error leaked")
		}
	}

	s.err = nil

	for _, test := range []struct {
		body string
		code int
	}{
		{strings.Repeat("x", 257), 413},
		{`{} {}`, 400},
		{`{"unknown":true}`, 400},
		{``, 400},
	} {
		w = httptest.NewRecorder()
		gateway.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/update", strings.NewReader(test.body)))

		if w.Code != test.code {
			t.Errorf("invalid body: got %d want %d: %s", w.Code, test.code, w.Body.String())
		}
	}

	req = httptest.NewRequest(http.MethodPost, "/update", strings.NewReader(`{"pair":"EUR/MXN"}`))
	req.Header.Add("Idempotency-Key", "a")
	req.Header.Add("Idempotency-Key", "b")
	w = httptest.NewRecorder()
	gateway.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("multiple keys accepted: %d", w.Code)
	}
}
