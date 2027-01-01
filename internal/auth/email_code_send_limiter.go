package auth

import (
	"log/slog"
	"slices"
	"sync"
	"time"
)

const (
	codeRequestWindow             = 5 * time.Minute
	requestsThatLimitEachAddress  = 50
	requestsThatBlockEveryAddress = 200
	everyAddressBlockDuration     = 10 * time.Minute
)

type acceptedCodeRequest struct {
	clientAddress string
	acceptedAt    time.Time
}

type emailCodeSendLimiter struct {
	lock           sync.Mutex
	recentRequests []acceptedCodeRequest
	blockedUntil   time.Time
}

func (limiter *emailCodeSendLimiter) wouldRefuse(clientAddress string, now time.Time) bool {
	limiter.lock.Lock()
	defer limiter.lock.Unlock()

	limiter.forgetOldRequests(now)
	return limiter.refusesWhileLocked(clientAddress, now)
}

func (limiter *emailCodeSendLimiter) countIfAllowed(clientAddress string, now time.Time) bool {
	limiter.lock.Lock()
	defer limiter.lock.Unlock()

	limiter.forgetOldRequests(now)
	if limiter.refusesWhileLocked(clientAddress, now) {
		return false
	}

	limiter.recentRequests = append(limiter.recentRequests, acceptedCodeRequest{clientAddress: clientAddress, acceptedAt: now})
	switch len(limiter.recentRequests) {
	case requestsThatLimitEachAddress:
		slog.Warn("many email code requests, each address is limited to one per window", "requests", requestsThatLimitEachAddress, "window", codeRequestWindow.String())
	case requestsThatBlockEveryAddress:
		limiter.blockedUntil = now.Add(everyAddressBlockDuration)
		slog.Warn("too many email code requests, all are refused for a while", "requests", requestsThatBlockEveryAddress, "refusedFor", everyAddressBlockDuration.String())
		return false
	}
	return true
}

func (limiter *emailCodeSendLimiter) forgetOldRequests(now time.Time) {
	limiter.recentRequests = slices.DeleteFunc(limiter.recentRequests, func(request acceptedCodeRequest) bool {
		return now.Sub(request.acceptedAt) >= codeRequestWindow
	})
}

func (limiter *emailCodeSendLimiter) refusesWhileLocked(clientAddress string, now time.Time) bool {
	if now.Before(limiter.blockedUntil) {
		return true
	}
	if len(limiter.recentRequests) < requestsThatLimitEachAddress {
		return false
	}
	return slices.ContainsFunc(limiter.recentRequests, func(request acceptedCodeRequest) bool {
		return request.clientAddress == clientAddress
	})
}
