// Package metrics exposes Prometheus metrics on /metrics (bearer token).
package metrics

import (
	"crypto/subtle"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	// HTTPRequests counts API requests.
	HTTPRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "wavehouse_http_requests_total", Help: "API requests by route, method and status.",
	}, []string{"route", "method", "status"})
	// HTTPDuration measures API request durations.
	HTTPDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "wavehouse_http_request_duration_seconds", Help: "API request duration by route and method.",
		Buckets: prometheus.DefBuckets,
	}, []string{"route", "method"})
	// DirectAPIFailures counts failed calls of the services' own web APIs
	// (a rising number means a changed API; yt-dlp is used meanwhile).
	DirectAPIFailures = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "wavehouse_direct_api_failures_total", Help: "Failed calls of the services' web APIs by service and call.",
	}, []string{"service", "call"})
)

// Handler serves the metrics when token is set and the request carries it.
func Handler(token string) http.Handler {
	h := promhttp.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			http.NotFound(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}
