package utils

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// rateLimitNow is the limiter's clock. A variable only so a test can age a
// window past the minute without sleeping through it.
var rateLimitNow = time.Now

// RateLimit is a per-IP fixed-window limiter for unauthenticated routes.
// In-process and therefore per-instance: sufficient here, because the point is
// not to defend an unguessable token but to keep an anonymous database-hitting
// endpoint from being hammered.
//
// Behind TLS termination this depends on Gin's SetTrustedProxies being
// configured, or every request appears to come from the proxy and they all
// share one budget.
func RateLimit(perMinute int) gin.HandlerFunc {
	type bucket struct {
		count  int
		window time.Time
	}
	var (
		mu      sync.Mutex
		buckets = map[string]*bucket{}
	)

	return func(c *gin.Context) {
		now := rateLimitNow()
		ip := c.ClientIP()

		mu.Lock()
		b, ok := buckets[ip]
		if !ok || now.Sub(b.window) >= time.Minute {
			b = &bucket{count: 0, window: now}
			buckets[ip] = b
		}
		b.count++
		over := b.count > perMinute

		// Opportunistic sweep so the map cannot grow without bound.
		if len(buckets) > 10000 {
			for k, v := range buckets {
				if now.Sub(v.window) >= time.Minute {
					delete(buckets, k)
				}
			}
		}
		mu.Unlock()

		if over {
			c.AbortWithStatusJSON(http.StatusTooManyRequests,
				gin.H{"error": "Terlalu banyak permintaan. Coba lagi beberapa saat lagi."})
			return
		}
		c.Next()
	}
}
