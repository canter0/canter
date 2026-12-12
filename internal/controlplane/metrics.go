package controlplane

import (
	"net"
	"net/http"
	"strings"

	"github.com/felixge/httpsnoop"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type httpMetrics struct {
	registry *prometheus.Registry
	handler  http.Handler
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	inFlight prometheus.Gauge
}

func newHTTPMetrics() *httpMetrics {
	registry := prometheus.NewRegistry()
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "canter",
		Subsystem: "http",
		Name:      "requests_total",
		Help:      "Control-plane HTTP requests partitioned by normalized route, method, and status class.",
	}, []string{"route", "method", "status_class"})
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "canter",
		Subsystem: "http",
		Name:      "request_duration_seconds",
		Help:      "Control-plane HTTP request duration by normalized route and method.",
		Buckets:   []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
	}, []string{"route", "method"})
	inFlight := prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: "canter",
		Subsystem: "http",
		Name:      "requests_in_flight",
		Help:      "Control-plane HTTP requests currently being served.",
	})
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		requests,
		duration,
		inFlight,
	)
	return &httpMetrics{
		registry: registry,
		handler:  promhttp.HandlerFor(registry, promhttp.HandlerOpts{}),
		requests: requests,
		duration: duration,
		inFlight: inFlight,
	}
}

func (m *httpMetrics) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !metricsRemoteAllowed(r) {
		http.NotFound(w, r)
		return
	}
	m.handler.ServeHTTP(w, r)
}

func (m *httpMetrics) observe(w http.ResponseWriter, r *http.Request, route string, next http.Handler) {
	method := metricsMethod(r.Method)
	m.inFlight.Inc()
	defer m.inFlight.Dec()
	captured := httpsnoop.CaptureMetricsFn(w, func(capturedW http.ResponseWriter) {
		next.ServeHTTP(capturedW, r)
	})
	m.requests.WithLabelValues(route, method, metricsStatusClass(captured.Code)).Inc()
	m.duration.WithLabelValues(route, method).Observe(captured.Duration.Seconds())
}

func metricsRemoteAllowed(r *http.Request) bool {
	if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" {
		return false
	}
	if !metricsHostIsLoopback(r.Host) {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func metricsHostIsLoopback(value string) bool {
	host, _, err := net.SplitHostPort(value)
	if err != nil {
		host = value
	}
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func metricsMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
		return method
	default:
		return "other"
	}
}

func metricsStatusClass(status int) string {
	if status < 100 || status > 999 {
		return "unknown"
	}
	return [...]string{"", "1xx", "2xx", "3xx", "4xx", "5xx", "6xx", "7xx", "8xx", "9xx"}[status/100]
}

var metricsV1Routes = map[string]string{
	"faq":                           "/v1/faq",
	"acquisition":                   "/v1/acquisition",
	"agent":                         "/v1/agent",
	"agent-pairings":                "/v1/agent-pairings",
	"auth":                          "/v1/auth",
	"billing":                       "/v1/billing",
	"change-approvals":              "/v1/change-approvals",
	"ci":                            "/v1/ci",
	"device":                        "/v1/device",
	"executions":                    "/v1/executions",
	"initial-deployment-executions": "/v1/initial-deployment-executions",
	"installations":                 "/v1/installations",
	"me":                            "/v1/me",
	"node":                          "/v1/node",
	"wren-extension-events":         "/v1/wren-extension-events",
	"workspace-invites":             "/v1/workspace-invites",
	"workspaces":                    "/v1/workspaces",
}

func metricsRoute(h *HTTPServer, r *http.Request) string {
	if h.isPreviewHost(r) {
		return "sandbox-preview"
	}
	path := r.URL.Path
	switch path {
	case "/healthz", "/readyz", "/mcp", "/internal/preview-ask", "/v1/wren-model/chat/completions":
		return path
	}
	if strings.HasPrefix(path, "/v1/wren-message-webhooks/") {
		return "/v1/wren-message-webhooks"
	}
	// Use only static labels. Avoid splitting the rest of a long path or
	// retaining any client-supplied suffix in the metrics registry.
	if rest, ok := strings.CutPrefix(strings.Trim(path, "/"), "v1/"); ok {
		family, _, _ := strings.Cut(rest, "/")
		if label, ok := metricsV1Routes[family]; ok {
			return label
		}
		return "/v1/unknown"
	}
	return "other"
}
