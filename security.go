package main

// security.go: rate limiting, client IP detection and HTTP security headers.

import (
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type tokenBucket struct {
	mu     sync.Mutex
	rate   float64 // tokens per second
	burst  float64
	tokens float64
	last   time.Time
}

func newTokenBucket(rate, burst float64) *tokenBucket {
	return &tokenBucket{rate: rate, burst: burst, tokens: burst, last: time.Now()}
}

func (b *tokenBucket) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.tokens += now.Sub(b.last).Seconds() * b.rate
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// ipLimiter keeps one token bucket per client IP.
type ipLimiter struct {
	mu      sync.Mutex
	rate    float64
	burst   float64
	buckets map[string]*tokenBucket
}

func newIPLimiter(perMinute, burst float64) *ipLimiter {
	l := &ipLimiter{rate: perMinute / 60, burst: burst, buckets: map[string]*tokenBucket{}}
	go func() {
		for range time.Tick(10 * time.Minute) {
			l.mu.Lock()
			for k, b := range l.buckets {
				b.mu.Lock()
				full := time.Since(b.last) > time.Duration(l.burst/l.rate)*time.Second
				b.mu.Unlock()
				if full {
					delete(l.buckets, k)
				}
			}
			l.mu.Unlock()
		}
	}()
	return l
}

func (l *ipLimiter) allow(ip string) bool {
	l.mu.Lock()
	b := l.buckets[ip]
	if b == nil {
		b = newTokenBucket(l.rate, l.burst)
		l.buckets[ip] = b
	}
	l.mu.Unlock()
	return b.allow()
}

// connCounter caps the live connections (WebSockets) one IP may hold at once, so nobody can tie up the server's
// memory with thousands of open sockets. The cap is far above any household or party: a TV, phones and watchers.
type connCounter struct {
	mu  sync.Mutex
	max int
	n   map[string]int
}

func newConnCounter(max int) *connCounter { return &connCounter{max: max, n: map[string]int{}} }

func (c *connCounter) acquire(ip string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[ip] >= c.max {
		return false
	}
	c.n[ip]++
	return true
}

func (c *connCounter) release(ip string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[ip]--; c.n[ip] <= 0 {
		delete(c.n, ip)
	}
}

// readBodyWithin gives a request d to send its body, so a client can't hold a connection open by trickling one in
// (the server's ReadHeaderTimeout only covers the headers, and WebSockets need no deadline). Call the returned
// func when the body has been read: on success it lifts the deadline, which would otherwise cut off a long
// response (streamed speech); after a failed read it stays, so the connection closes instead of waiting for
// the rest of the body.
func readBodyWithin(w http.ResponseWriter, d time.Duration) (done func(err error)) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(d))
	return func(err error) {
		if err == nil || errors.Is(err, io.EOF) {
			_ = rc.SetReadDeadline(time.Time{})
		}
	}
}

// clientIP: a reverse proxy (exe.dev, Caddy, nginx) appends the real client IP as the LAST X-Forwarded-For entry
// (earlier entries are client-supplied and can be spoofed).
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// www.gstatic.com serves the Google Cast sender SDK (phones casting the board to a TV).
const csp = "default-src 'self'; script-src 'self' https://www.gstatic.com; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"font-src 'self'; connect-src 'self' ws: wss:; media-src 'self' data:; object-src 'none'; base-uri 'none'; " +
	"form-action 'self'; frame-ancestors 'none'"

// The Cast receiver runs inside the Chromecast/Google TV and needs Google's receiver SDK.
const castCSP = "default-src 'self'; script-src 'self' https://www.gstatic.com; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https://www.gstatic.com; font-src 'self'; connect-src 'self' ws: wss: https://*.gstatic.com https://*.google.com; " +
	"media-src 'self' data: blob:; object-src 'none'; base-uri 'none'"

// The policies actually sent: csp and castCSP plus the music stations' origins in media-src (see music.go).
var cspHeader, castCSPHeader = csp, castCSP

func setMediaSources(origins []string) {
	cspHeader, castCSPHeader = csp, castCSP
	if len(origins) == 0 {
		return
	}
	extra := " " + strings.Join(origins, " ")
	cspHeader = strings.Replace(csp, "media-src 'self' data:", "media-src 'self' data:"+extra, 1)
	castCSPHeader = strings.Replace(castCSP, "media-src 'self' data: blob:", "media-src 'self' data: blob:"+extra, 1)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", cspHeader)
		hd.Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path != "/cast" {
			hd.Set("X-Frame-Options", "DENY")
		}
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		hd.Set("Cross-Origin-Opener-Policy", "same-origin")
		if r.Header.Get("X-Forwarded-Proto") == "https" {
			hd.Set("Strict-Transport-Security", "max-age=31536000")
		}
		h.ServeHTTP(w, r)
	})
}
