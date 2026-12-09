package auth

import (
	"testing"
	"time"
)

func TestRegistrationLimiterBlocksRepeatedAttemptsPerAddress(t *testing.T) {
	limiter := NewRegistrationLimiter()
	now := time.Now()

	for attempt := 0; attempt < registrationAttemptLimit; attempt++ {
		allowed, _ := limiter.allowAt("192.0.2.1", now)
		if !allowed {
			t.Fatalf("attempt %d was unexpectedly blocked", attempt+1)
		}
	}
	allowed, retryAfter := limiter.allowAt("192.0.2.1", now)
	if allowed {
		t.Fatal("request beyond the per-address limit was allowed")
	}
	if retryAfter != registrationWindow {
		t.Fatalf("retry delay = %s, want %s", retryAfter, registrationWindow)
	}
}

func TestRegistrationLimiterResetsAfterWindowAndSeparatesAddresses(t *testing.T) {
	limiter := NewRegistrationLimiter()
	now := time.Now()

	for attempt := 0; attempt < registrationAttemptLimit; attempt++ {
		limiter.allowAt("192.0.2.1", now)
	}
	if allowed, _ := limiter.allowAt("192.0.2.2", now); !allowed {
		t.Fatal("a different address was blocked")
	}
	if allowed, _ := limiter.allowAt("192.0.2.1", now.Add(registrationWindow)); !allowed {
		t.Fatal("address remained blocked after the window expired")
	}
}
