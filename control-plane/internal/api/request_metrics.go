package api

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// requestStats counts the requests that the panel answers, for its SLOs: docs/runbooks/SLO.md (#480).
type requestStats struct {
	byClass [6]atomic.Int64 // 5: answers 5xx
	buckets [len(requestBuckets)]atomic.Int64
	micros  atomic.Int64
}

var requestBuckets = [...]float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

var requests requestStats

// statusWriter remembers the status. Unwrap gives the rest to http.ResponseController.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Flush()                      { _ = http.NewResponseController(w.ResponseWriter).Flush() }
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// WithRequestMetrics leaves out the requests that wait on purpose, such as the ones of the agents that
// listen for changes and the terminals.
func WithRequestMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		path := request.URL.Path
		waits := strings.HasSuffix(path, "/WatchDesired") || strings.HasSuffix(path, "/ConnectStream") || strings.HasSuffix(path, "ws")
		if waits || !(strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/hooks/") || strings.HasPrefix(path, "/auth/") || path == "/mcp") {
			next.ServeHTTP(response, request)
			return
		}
		writer := &statusWriter{ResponseWriter: response}
		started := time.Now()
		defer func() {
			// A panic becomes a closed connection.
			if err := recover(); err != nil {
				requests.add(http.StatusInternalServerError, time.Since(started))
				panic(err)
			}
			requests.add(writer.status, time.Since(started))
		}()
		next.ServeHTTP(writer, request)
	})
}

func (s *requestStats) add(status int, took time.Duration) {
	if status == 0 {
		status = http.StatusOK
	}
	s.byClass[min(max(status/100, 1), 5)].Add(1)
	s.micros.Add(took.Microseconds())
	for i, limit := range requestBuckets {
		if took.Seconds() <= limit {
			s.buckets[i].Add(1)
		}
	}
}

func (s *requestStats) write(out *strings.Builder) {
	var total int64
	out.WriteString("# TYPE norix_http_requests_total counter\n")
	for class := 1; class <= 5; class++ {
		count := s.byClass[class].Load()
		total += count
		fmt.Fprintf(out, "norix_http_requests_total{code=\"%dxx\"} %d\n", class, count)
	}
	out.WriteString("# TYPE norix_http_request_duration_seconds histogram\n")
	for i, limit := range requestBuckets {
		fmt.Fprintf(out, "norix_http_request_duration_seconds_bucket{le=\"%g\"} %d\n", limit, min(s.buckets[i].Load(), total))
	}
	fmt.Fprintf(out, "norix_http_request_duration_seconds_bucket{le=\"+Inf\"} %d\n", total)
	fmt.Fprintf(out, "norix_http_request_duration_seconds_sum %g\n", float64(s.micros.Load())/1e6)
	fmt.Fprintf(out, "norix_http_request_duration_seconds_count %d\n", total)
}
