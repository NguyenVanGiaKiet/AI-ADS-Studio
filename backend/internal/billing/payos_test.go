package billing

import "testing"

func TestNewGatewayFromEnvDefaultsOptionalRedirectURLs(t *testing.T) {
	t.Setenv("PAYOS_CLIENT_ID", "client-id")
	t.Setenv("PAYOS_API_KEY", "api-key")
	t.Setenv("PAYOS_CHECKSUM_KEY", "checksum-key")
	t.Setenv("PAYOS_RETURN_URL", "")
	t.Setenv("PAYOS_CANCEL_URL", "")

	gateway, err := NewGatewayFromEnv()
	if err != nil {
		t.Fatalf("create PayOS gateway with required credentials: %v", err)
	}
	if gateway.returnURL != defaultPayOSRedirectURL {
		t.Errorf("return URL = %q, want default %q", gateway.returnURL, defaultPayOSRedirectURL)
	}
	if gateway.cancelURL != defaultPayOSRedirectURL {
		t.Errorf("cancel URL = %q, want default %q", gateway.cancelURL, defaultPayOSRedirectURL)
	}
}

func TestNewGatewayFromEnvKeepsConfiguredRedirectURLs(t *testing.T) {
	t.Setenv("PAYOS_CLIENT_ID", "client-id")
	t.Setenv("PAYOS_API_KEY", "api-key")
	t.Setenv("PAYOS_CHECKSUM_KEY", "checksum-key")
	t.Setenv("PAYOS_RETURN_URL", "https://example.com/return")
	t.Setenv("PAYOS_CANCEL_URL", "https://example.com/cancel")

	gateway, err := NewGatewayFromEnv()
	if err != nil {
		t.Fatalf("create PayOS gateway with configured redirect URLs: %v", err)
	}
	if gateway.returnURL != "https://example.com/return" {
		t.Errorf("return URL = %q, want configured return URL", gateway.returnURL)
	}
	if gateway.cancelURL != "https://example.com/cancel" {
		t.Errorf("cancel URL = %q, want configured cancel URL", gateway.cancelURL)
	}
}
