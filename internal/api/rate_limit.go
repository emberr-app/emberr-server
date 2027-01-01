package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/emberr-app/emberr-server/internal/store"
)

const (
	requestsPerIP         = 10
	ipLimitWindow         = time.Minute
	waitlistRequestsPerIP = 10
	waitlistIPLimitWindow = time.Hour
	requestsPerAccount    = 10
	accountLimitWindow    = time.Minute
)

func limitRequestsPerIP(rateLimits store.RateLimitTable, path string, next http.HandlerFunc) http.HandlerFunc {
	return limitRequests(rateLimits, ipLimitKeyFor(path), requestsPerIP, ipLimitWindow, next)
}

func limitWaitlistRequestsPerIP(rateLimits store.RateLimitTable, next http.HandlerFunc) http.HandlerFunc {
	return limitRequests(rateLimits, ipLimitKeyFor(waitlistPath), waitlistRequestsPerIP, waitlistIPLimitWindow, next)
}

func ipLimitKeyFor(path string) func(r *http.Request) string {
	return func(r *http.Request) string { return "ip:" + clientAddress(r.Context()) + ":" + path }
}

func limitRequestsPerAccount(rateLimits store.RateLimitTable, path string, next http.HandlerFunc) http.HandlerFunc {
	limitKeyFor := func(r *http.Request) string {
		return "account:" + strconv.FormatInt(signedInAccountID(r.Context()), 10) + ":" + path
	}
	return limitRequests(rateLimits, limitKeyFor, requestsPerAccount, accountLimitWindow, next)
}

func limitRequests(rateLimits store.RateLimitTable, limitKeyFor func(r *http.Request) string, limit int, window time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		allowed, err := rateLimits.CountAttempt(r.Context(), limitKeyFor(r), limit, window, time.Now())
		if err != nil {
			writeError(w, r, err)
			return
		}
		if !allowed {
			writeError(w, r, errTooManyRequests)
			return
		}
		next(w, r)
	}
}
