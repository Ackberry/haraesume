package httputil

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"backend/config"
)

func TestGenerationCooldown(t *testing.T) {
	const optimize = "/api/optimize"
	const generate = "/api/generate-application-package"
	for _, tc := range []struct {
		name, exemptUID, userID string
		wantSecond              int
	}{
		{"exact match", "owner", "owner", http.StatusOK},
		{"different account", "owner", "other", http.StatusTooManyRequests},
		{"case mismatch", "owner", "Owner", http.StatusTooManyRequests},
		{"unset", "", "owner", http.StatusTooManyRequests},
		{"missing identity", "", "", http.StatusTooManyRequests},
		{"anonymous misconfiguration", config.AnonymousUserID, config.AnonymousUserID, http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uid := tc.userID
			limiter := NewRateLimiter(time.Minute, func(*http.Request) string { return uid }, tc.exemptUID)
			mux := http.NewServeMux()
			for _, path := range []string{optimize, generate} {
				mux.Handle(path, WithRateLimit(limiter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusOK)
				})))
			}
			request := func(path string, want int) {
				t.Helper()
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
				if w.Code != want {
					t.Fatalf("%s returned %d, want %d", path, w.Code, want)
				}
				if want == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "" {
					t.Fatal("missing Retry-After")
				}
			}
			request(optimize, http.StatusOK)
			request(generate, tc.wantSecond)
			request(optimize, tc.wantSecond)
			uid = "another-user"
			request(generate, http.StatusOK)
			request(optimize, http.StatusTooManyRequests)
		})
	}
}
