package gateway

import (
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/ratelimit"
)

const (
	defaultMaxRateLimitEntries = 10000
	rateLimitErrorBody         = "{\"code\":8,\"message\":\"too many requests, please try again later\"}\n"
)

type tokenBucket struct {
	tokens     float64
	lastRefill time.Time
}

type authRateLimiter struct {
	capacity   float64
	refillRate float64
	window     time.Duration
	trustProxy bool
	maxEntries int
	now        func() time.Time

	mu        sync.Mutex
	buckets   map[string]*tokenBucket
	lastSweep time.Time
}

func newAuthRateLimiter(cfg ratelimit.Config, now func() time.Time, maxEntries int) *authRateLimiter {
	if now == nil {
		now = time.Now
	}
	if maxEntries <= 0 {
		maxEntries = defaultMaxRateLimitEntries
	}

	return &authRateLimiter{
		capacity:   float64(cfg.Requests),
		refillRate: float64(cfg.Requests) / cfg.Window.Seconds(),
		window:     cfg.Window,
		trustProxy: cfg.TrustProxy,
		maxEntries: maxEntries,
		now:        now,
		buckets:    make(map[string]*tokenBucket),
		lastSweep:  now(),
	}
}

func (l *authRateLimiter) allow(key string) (bool, int) {
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= l.maxEntries || now.Sub(l.lastSweep) >= l.window {
		l.sweepLocked(now)
	}

	bucket, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.maxEntries {
			l.evictOldestLocked()
		}
		bucket = &tokenBucket{
			tokens:     l.capacity,
			lastRefill: now,
		}
		l.buckets[key] = bucket
	} else if elapsed := now.Sub(bucket.lastRefill).Seconds(); elapsed > 0 {
		bucket.tokens = min(l.capacity, bucket.tokens+elapsed*l.refillRate)
		bucket.lastRefill = now
	}

	if bucket.tokens >= 1 {
		bucket.tokens--
		return true, 0
	}

	waitSeconds := int(math.Ceil((1 - bucket.tokens) / l.refillRate))
	return false, max(1, waitSeconds)
}

func (l *authRateLimiter) sweepLocked(now time.Time) {
	for k, b := range l.buckets {
		if now.Sub(b.lastRefill) >= l.window {
			delete(l.buckets, k)
		}
	}
	l.lastSweep = now
}

func (l *authRateLimiter) evictOldestLocked() {
	var (
		oldestKey  string
		oldestTime time.Time
		found      bool
	)
	for k, b := range l.buckets {
		if !found || b.lastRefill.Before(oldestTime) {
			oldestKey = k
			oldestTime = b.lastRefill
			found = true
		}
	}
	if found {
		delete(l.buckets, oldestKey)
	}
}

func withAuthRateLimit(next http.Handler, cfg ratelimit.Config, log *slog.Logger) http.Handler {
	return withAuthRateLimiter(next, newAuthRateLimiter(cfg, nil, defaultMaxRateLimitEntries), log)
}

func withAuthRateLimiter(next http.Handler, limiter *authRateLimiter, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isRateLimitedAuthRequest(r) {
			next.ServeHTTP(w, r)
			return
		}

		key := clientIP(r, limiter.trustProxy)
		allowed, retryAfter := limiter.allow(key)
		if !allowed {
			log.Warn("Auth rate limit exceeded",
				"path", r.URL.Path,
				"client", key,
				"retry_after", retryAfter,
			)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(rateLimitErrorBody))
			return
		}

		next.ServeHTTP(w, r)
	})
}

func isRateLimitedAuthRequest(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}

	return r.URL.Path == "/v1/auth/login" || r.URL.Path == "/v1/auth/register"
}

func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			for part := range strings.SplitSeq(xff, ",") {
				if addr, err := netip.ParseAddr(strings.TrimSpace(part)); err == nil {
					return addr.Unmap().String()
				}
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if addr, err := netip.ParseAddr(xri); err == nil {
				return addr.Unmap().String()
			}
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String()
	}

	return host
}
