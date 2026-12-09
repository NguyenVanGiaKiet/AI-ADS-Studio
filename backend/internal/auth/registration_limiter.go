package auth

import (
	"sync"
	"time"
)

const (
	registrationAttemptLimit = 5
	registrationWindow       = 15 * time.Minute
	registrationCleanupEvery = time.Minute
)

type registrationWindowState struct {
	startedAt time.Time
	attempts  int
}

type RegistrationLimiter struct {
	mu          sync.Mutex
	windows     map[string]registrationWindowState
	lastCleanup time.Time
}

func NewRegistrationLimiter() *RegistrationLimiter {
	return &RegistrationLimiter{
		windows:     make(map[string]registrationWindowState),
		lastCleanup: time.Now(),
	}
}

func (l *RegistrationLimiter) Allow(remoteAddress string) (bool, time.Duration) {
	return l.allowAt(remoteAddress, time.Now())
}

func (l *RegistrationLimiter) allowAt(remoteAddress string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastCleanup) >= registrationCleanupEvery {
		for address, state := range l.windows {
			if now.Sub(state.startedAt) >= registrationWindow {
				delete(l.windows, address)
			}
		}
		l.lastCleanup = now
	}

	state, exists := l.windows[remoteAddress]
	if !exists || now.Sub(state.startedAt) >= registrationWindow {
		l.windows[remoteAddress] = registrationWindowState{startedAt: now, attempts: 1}
		return true, 0
	}
	if state.attempts >= registrationAttemptLimit {
		return false, registrationWindow - now.Sub(state.startedAt)
	}

	state.attempts++
	l.windows[remoteAddress] = state
	return true, 0
}
