package common

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

type requestBodyMetricsKey struct{}

type requestBodyMetrics struct {
	bytes    int64
	readTime time.Duration
	complete atomic.Bool
}

type measuredRequestBody struct {
	io.ReadCloser
	length  int64
	metrics *requestBodyMetrics
}

// MeasureRequestBody wraps the original HTTP body before decompression or replay.
// Keep the counters on the request context so nested routers see the same upload.
func MeasureRequestBody(r *http.Request) *http.Request {
	if r.Body == nil || r.Body == http.NoBody || r.Context().Value(requestBodyMetricsKey{}) != nil {
		return r
	}
	metrics := &requestBodyMetrics{}
	r = r.WithContext(context.WithValue(r.Context(), requestBodyMetricsKey{}, metrics))
	r.Body = &measuredRequestBody{ReadCloser: r.Body, length: r.ContentLength, metrics: metrics}
	return r
}

func (b *measuredRequestBody) Read(p []byte) (int, error) {
	// Only count time inside the original Read calls. In particular, gzip can
	// read a header long before the handler consumes the rest of the body.
	m := b.metrics
	if m.complete.Load() {
		return b.ReadCloser.Read(p)
	}
	start := time.Now()
	n, err := b.ReadCloser.Read(p)
	m.readTime += time.Since(start)
	m.bytes += int64(n)
	if err != nil && err != io.EOF {
		return n, err
	}
	if (b.length > 0 && m.bytes == b.length) || (b.length <= 0 && err == io.EOF) {
		// Publish an immutable snapshot even if logging runs on another goroutine.
		m.complete.Store(true)
	}
	return n, err
}

// RequestBodyRead returns the gateway's read time and byte count only for a
// complete, nonempty upload. An unread or interrupted body has no measurement.
func RequestBodyRead(r *http.Request) (time.Duration, int64) {
	if r != nil {
		m, _ := r.Context().Value(requestBodyMetricsKey{}).(*requestBodyMetrics)
		if m != nil && m.complete.Load() && m.bytes > 0 {
			return m.readTime, m.bytes
		}
	}
	return 0, 0
}
