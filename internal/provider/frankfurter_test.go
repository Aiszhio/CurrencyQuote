package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestFetch - проверяет точность цены и отклонение неверных или слишком больших ответов
func TestFetch(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		status    int
		limit     int64
		wantError bool
	}{
		{
			name:      "exact",
			body:      `[{"base":"EUR","quote":"MXN","date":"2026-01-02","rate":20.123456789012345678}]`,
			status:    200,
			limit:     4096,
			wantError: false,
		},
		{
			name:      "HTTP failure",
			body:      `{}`,
			status:    503,
			limit:     4096,
			wantError: true,
		},
		{
			name:      "malformed",
			body:      `[`,
			status:    200,
			limit:     4096,
			wantError: true,
		},
		{
			name:      "wrong pair",
			body:      `[{"base":"USD","quote":"MXN","date":"2026-01-02","rate":20}]`,
			status:    200,
			limit:     4096,
			wantError: true,
		},
		{
			name:      "missing rate",
			body:      `[{"base":"EUR","quote":"MXN","date":"2026-01-02"}]`,
			status:    200,
			limit:     4096,
			wantError: true,
		},
		{
			name:      "wrong date",
			body:      `[{"base":"EUR","quote":"MXN","date":"yesterday","rate":20}]`,
			status:    200,
			limit:     4096,
			wantError: true,
		},
		{
			name:      "rounding",
			body:      `[{"base":"EUR","quote":"MXN","date":"2026-01-02","rate":0.0000000000000000001}]`,
			status:    200,
			limit:     4096,
			wantError: true,
		},
		{
			name:      "too large",
			body:      `[{"base":"EUR"}]`,
			status:    200,
			limit:     4,
			wantError: true,
		},
		{
			name:      "extra JSON",
			body:      `[] {}`,
			status:    200,
			limit:     4096,
			wantError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("base") != "EUR" || r.URL.Query().Get("quotes") != "MXN" {
					t.Error("wrong provider query")
				}

				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()

			rate, err := New(server.Client(), server.URL, test.limit).Fetch(context.Background(), "EUR/MXN")
			if (err != nil) != test.wantError {
				t.Fatalf("rate %+v, error %v", rate, err)
			}

			if !test.wantError && rate.Price != "20.123456789012345678" {
				t.Fatalf("precision lost: %s", rate.Price)
			}
		})
	}
}

// TestFetchCancellation - проверяет освобождение ресурсов активного HTTP-запроса при отмене
func TestFetchCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)

	go func() {
		_, err := New(server.Client(), server.URL, 4096).Fetch(ctx, "EUR/MXN")
		done <- err
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("provider did not start")
	}

	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled request succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("provider ignored cancellation")
	}
}
