package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// TimeoutMiddleware enforces a maximum execution time for incoming requests
// File uploads and downloads are exempt to prevent legitimate large transfers from being aborted
func TimeoutMiddleware(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip timeout for download and upload endpoints (streams can take minutes)
			isDownload := strings.HasPrefix(r.URL.Path, "/api/storage/file/download")
			isUpload := r.Method == http.MethodPost && r.URL.Path == "/api/storage/file"

			if isDownload || isUpload {
				next.ServeHTTP(w, r)
				return
			}

			// Apply timeout to all other endpoints
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()

			r = r.WithContext(ctx)

			tw := &timeoutWriter{ResponseWriter: w}
			done := make(chan bool)

			go func() {
				defer func() {
					if err := recover(); err != nil {
						tw.WriteHeader(http.StatusInternalServerError)
					}
					done <- true
				}()
				next.ServeHTTP(tw, r)
			}()

			select {
			case <-done:
				return
			case <-ctx.Done():
				tw.mu.Lock()
				tw.timedOut = true
				if !tw.wroteHeader {
					tw.ResponseWriter.WriteHeader(http.StatusGatewayTimeout)
					tw.ResponseWriter.Write([]byte(`{"error":"Gateway Timeout","code":504}`))
				}
				tw.mu.Unlock()
			}
		})
	}
}

// timeoutWriter prevents the handler from writing data if the timeout has already fired
type timeoutWriter struct {
	http.ResponseWriter
	mu          sync.Mutex
	timedOut    bool
	wroteHeader bool
}

func (tw *timeoutWriter) WriteHeader(code int) {
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if tw.timedOut {
		return
	}
	tw.wroteHeader = true
	tw.ResponseWriter.WriteHeader(code)
}

func (tw *timeoutWriter) Write(b []byte) (int, error) {
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if tw.timedOut {
		return 0, http.ErrHandlerTimeout
	}
	if !tw.wroteHeader {
		tw.wroteHeader = true
	}
	return tw.ResponseWriter.Write(b)
}
