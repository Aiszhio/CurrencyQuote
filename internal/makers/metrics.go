package makers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics - хранит отдельный реестр метрик с ограниченными наборами значений меток
type Metrics struct {
	registry  *prometheus.Registry
	requests  *prometheus.CounterVec
	latency   *prometheus.HistogramVec
	attempts  *prometheus.CounterVec
	finished  *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	dbRetries prometheus.Counter
}

// NewMetrics - регистрирует метрики HTTP, воркера, процесса и среды Go
func NewMetrics() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "quotes_http_requests_total",
				Help: "HTTP requests by bounded route, method and status",
			},
			[]string{"route", "method", "status"},
		),
		latency: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "quotes_http_duration_seconds",
				Help:    "HTTP request duration",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"route", "method"},
		),
		attempts: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "quotes_provider_attempts_total",
				Help: "Provider call outcomes",
			},
			[]string{"outcome"},
		),
		finished: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "quotes_operations_total",
				Help: "Observed persisted operation outcomes",
			},
			[]string{"outcome"},
		),
		duration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "quotes_worker_duration_seconds",
				Help:    "Active operation processing including retries",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"outcome"},
		),
		dbRetries: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "quotes_worker_database_retries_total",
			Help: "Worker database retry delays",
		}),
	}

	m.registry.MustRegister(
		m.requests,
		m.latency,
		m.attempts,
		m.finished,
		m.duration,
		m.dbRetries,
		prometheus.NewGoCollector(),
		prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}),
	)

	return m
}

// Attempt - учитывает обращение к поставщику с фиксированным набором исходов
func (m *Metrics) Attempt(outcome string) {
	m.attempts.WithLabelValues(outcome).Inc()
}

// Finished - учитывает подтверждённое сохранение результата операции
func (m *Metrics) Finished(outcome string, elapsed time.Duration) {
	m.finished.WithLabelValues(outcome).Inc()
	m.duration.WithLabelValues(outcome).Observe(elapsed.Seconds())
}

// DatabaseRetry - учитывает повтор воркера без включения текста ошибки БД в метки
func (m *Metrics) DatabaseRetry() {
	m.dbRetries.Inc()
}

// Handler - предоставляет обработчик выдачи метрик в формате Prometheus
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// statusWriter - сохраняет первый HTTP-статус для метрик запроса
type statusWriter struct {
	http.ResponseWriter
	status int
}

// WriteHeader - запоминает первый статус HTTP-ответа
func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}

// Write - учитывает неявный успешный статус перед записью тела ответа
func (w *statusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}

	return w.ResponseWriter.Write(body)
}

// Wrap - измеряет запросы с ограниченным набором маршрутов и методов в метках
func (m *Metrics) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		writer := &statusWriter{ResponseWriter: w}

		next.ServeHTTP(writer, r)

		if writer.status == 0 {
			writer.status = http.StatusOK
		}

		route := "other"

		switch r.URL.Path {
		case "/update", "/by-id", "/by-pair", "/metrics":
			route = r.URL.Path
		}

		method := "other"
		if r.Method == http.MethodGet || r.Method == http.MethodPost {
			method = r.Method
		}

		m.requests.WithLabelValues(route, method, strconv.Itoa(writer.status)).Inc()
		m.latency.WithLabelValues(route, method).Observe(time.Since(started).Seconds())
	})
}
