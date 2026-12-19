package desktophost

import (
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestOAuthWebViewRequestValidationAndSchemeMatching(t *testing.T) {
	_, _, schemes, err := validateOAuthWindowRequest(contract.OAuthWebViewRequest{
		LoginID:         "login_1",
		AuthURL:         "https://example.com/oauth/authorize?state=abc",
		CallbackSchemes: []string{"MyApp:", "http", "https"},
	})
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if !matchOAuthCallbackScheme("myapp://oauth/callback?code=123", schemes) {
		t.Fatalf("expected custom callback scheme to match")
	}
	if matchOAuthCallbackScheme("https://example.com/callback?code=123", schemes) {
		t.Fatalf("http/https should never be treated as custom callback scheme")
	}

	if _, _, _, err := validateOAuthWindowRequest(contract.OAuthWebViewRequest{
		LoginID: "login_2",
		AuthURL: "javascript:alert(1)",
	}); err == nil {
		t.Fatalf("expected javascript URL to be rejected")
	}

	mgr := NewOAuthWebViewManager(true)
	if err := mgr.OpenOAuthWindow(contract.OAuthWebViewRequest{
		LoginID:         "login_headless",
		AuthURL:         "https://example.com/login",
		CallbackSchemes: []string{"myapp"},
		Incognito:       true,
	}); err != nil {
		t.Fatalf("headless OpenOAuthWindow failed: %v", err)
	}
	mgr.CloseOAuthWindow("login_headless")
	mgr.CloseAll()
}
