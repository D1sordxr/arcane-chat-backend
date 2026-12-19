package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	logging "github.com/D1sordxr/packages/log"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/ratelimit"
)

func TestAuthRateLimiterAllowsBurstRejectsExcessAndRefills(t *testing.T) {
	t.Parallel()

	current := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	limiter := newAuthRateLimiter(
		ratelimit.Config{Requests: 2, Window: time.Minute},
		func() time.Time { return current },
		100,
	)

	handler := withLogging(
		withCORS(
			withAuthRateLimiter(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				}),
				limiter,
				logging.Discard(),
			),
			[]string{"https://chat.example.com"},
		),
		logging.Discard(),
	)

	doAuth := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`{}`))
		req.RemoteAddr = "203.0.113.10:50000"
		req.Header.Set("Origin", "https://chat.example.com")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := doAuth("/v1/auth/login"); rec.Code != http.StatusOK {
		t.Fatalf("attempt 1 status = %d, want 200", rec.Code)
	}
	if rec := doAuth("/v1/auth/register"); rec.Code != http.StatusOK {
		t.Fatalf("attempt 2 status = %d, want 200", rec.Code)
	}

	rec := doAuth("/v1/auth/login")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt 3 status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://chat.example.com" {
		t.Errorf("CORS header missing on 429: %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Error("X-Request-ID missing on 429")
	}
	retryAfter, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || retryAfter < 1 {
		t.Errorf("Retry-After = %q, want positive integer", rec.Header().Get("Retry-After"))
	}

	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err = json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode 429 body: %v", err)
	}
	if body.Code != 8 || body.Message == "" {
		t.Errorf("body = %+v, want code=8 and non-empty message", body)
	}

	current = current.Add(30 * time.Second)
	if rec := doAuth("/v1/auth/login"); rec.Code != http.StatusOK {
		t.Fatalf("after 30s refill status = %d, want 200", rec.Code)
	}
}

func TestAuthRateLimiterSkipsNonAuthAndPreflight(t *testing.T) {
	t.Parallel()

	current := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	limiter := newAuthRateLimiter(
		ratelimit.Config{Requests: 1, Window: time.Minute},
		func() time.Time { return current },
		100,
	)

	handler := withCORS(
		withAuthRateLimiter(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}),
			limiter,
			logging.Discard(),
		),
		[]string{"https://chat.example.com"},
	)

	preflight := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/v1/auth/login", nil)
	preflight.RemoteAddr = "203.0.113.10:50000"
	preflight.Header.Set("Origin", "https://chat.example.com")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, preflight)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", rec.Code)
	}

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/auth/me"},
		{http.MethodPost, "/v1/auth/logout"},
		{http.MethodGet, "/healthz"},
	} {
		for range 3 {
			req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil)
			req.RemoteAddr = "203.0.113.10:50000"
			r := httptest.NewRecorder()
			handler.ServeHTTP(r, req)
			if r.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d, want 200", tc.method, tc.path, r.Code)
			}
		}
	}

	login := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/login", nil)
	login.RemoteAddr = "203.0.113.10:50000"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, login)
	if rec.Code != http.StatusOK {
		t.Fatalf("first login after preflight/non-auth status = %d, want 200", rec.Code)
	}
}

func TestAuthRateLimiterProxyHeaderIsolation(t *testing.T) {
	t.Parallel()

	now := func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }

	t.Run("trust_proxy_uses_forwarded_ip", func(t *testing.T) {
		t.Parallel()

		limiter := newAuthRateLimiter(
			ratelimit.Config{Requests: 1, Window: time.Minute, TrustProxy: true},
			now,
			100,
		)
		handler := withAuthRateLimiter(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}),
			limiter,
			logging.Discard(),
		)

		send := func(xff string) int {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/login", nil)
			req.RemoteAddr = "10.244.0.10:40000"
			req.Header.Set("X-Forwarded-For", xff)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec.Code
		}

		if code := send("198.51.100.1, 10.244.0.1"); code != http.StatusOK {
			t.Fatalf("client1 first = %d, want 200", code)
		}
		if code := send("198.51.100.1, 10.244.0.1"); code != http.StatusTooManyRequests {
			t.Fatalf("client1 second = %d, want 429", code)
		}
		if code := send("198.51.100.2"); code != http.StatusOK {
			t.Fatalf("client2 first = %d, want 200", code)
		}
	})

	t.Run("untrusted_proxy_ignores_forwarded_ip", func(t *testing.T) {
		t.Parallel()

		limiter := newAuthRateLimiter(
			ratelimit.Config{Requests: 1, Window: time.Minute, TrustProxy: false},
			now,
			100,
		)
		handler := withAuthRateLimiter(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}),
			limiter,
			logging.Discard(),
		)

		req1 := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/login", nil)
		req1.RemoteAddr = "198.51.100.5:40001"
		req1.Header.Set("X-Forwarded-For", "198.51.100.1")
		rec1 := httptest.NewRecorder()
		handler.ServeHTTP(rec1, req1)
		if rec1.Code != http.StatusOK {
			t.Fatalf("first = %d, want 200", rec1.Code)
		}

		req2 := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/login", nil)
		req2.RemoteAddr = "198.51.100.5:40002"
		req2.Header.Set("X-Forwarded-For", "198.51.100.99")
		rec2 := httptest.NewRecorder()
		handler.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusTooManyRequests {
			t.Fatalf("spoofed XFF second = %d, want 429", rec2.Code)
		}
	})
}

func TestAuthRateLimiterBoundsMemory(t *testing.T) {
	t.Parallel()

	current := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	limiter := newAuthRateLimiter(
		ratelimit.Config{Requests: 2, Window: time.Minute},
		func() time.Time { return current },
		3,
	)

	for i := range 10 {
		current = current.Add(time.Second)
		allowed, _ := limiter.allow("198.51.100." + strconv.Itoa(i+1))
		if !allowed {
			t.Fatalf("fresh client %d should be allowed", i)
		}
		if len(limiter.buckets) > 3 {
			t.Fatalf("buckets len = %d, exceeded maxEntries 3", len(limiter.buckets))
		}
	}
}
