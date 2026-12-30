package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dragz-admin/server/internal/pkg/ctxkey"
	"dragz-admin/server/internal/plugin"
	"dragz-admin/server/internal/security"
)

func TestOAuth2RedirectValid(t *testing.T) {
	allow := "https://app.example.com/callback,http://localhost:3000/oauth"
	cases := []struct {
		redirect string
		want     bool
	}{
		{"https://app.example.com/callback", true},
		{"http://localhost:3000/oauth", true},
		{"https://app.example.com/callback/", false},
		{"https://app.example.com/callback?extra=1", false},
		{"https://app.example.com/callback#frag", false},
		{"https://*.example.com/callback", false},
		{"ftp://app.example.com/callback", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := oauth2RedirectValid(tc.redirect, allow); got != tc.want {
			t.Errorf("redirect %q: got %v, want %v", tc.redirect, got, tc.want)
		}
	}
}

func TestOAuth2CSVHelpers(t *testing.T) {
	set := oauth2CSVSet(" user_info , openid , user_info ")
	if !oauth2AllIn(set, oauth2CSVSet("user_info,openid")) {
		t.Fatal("expected subset to be accepted")
	}
	if oauth2AllIn(set, oauth2CSVSet("user_info,admin")) {
		t.Fatal("expected out-of-scope subset to be rejected")
	}
	if got := oauth2SortedCSV(set); got != "openid,user_info" {
		t.Fatalf("sorted csv = %q", got)
	}
}

func TestValidateOAuth2ClientInput(t *testing.T) {
	valid := func() saveOAuth2ClientRequest {
		enabled := true
		return saveOAuth2ClientRequest{
			ClientID: "portal_app", Secret: "s3cr3t",
			Status: &enabled, UserType: "both",
			AuthorizedGrantTypes:        "authorization_code,refresh_token",
			RedirectURIs:                "https://app.example.com/callback",
			Scopes:                      "user_info",
			AccessTokenValiditySeconds:  900,
			RefreshTokenValiditySeconds: 604800,
		}
	}
	cases := []struct {
		name   string
		mutate func(*saveOAuth2ClientRequest)
		ok     bool
	}{
		{"valid", func(*saveOAuth2ClientRequest) {}, true},
		{"reserved id", func(r *saveOAuth2ClientRequest) { r.ClientID = "default" }, false},
		{"bad id", func(r *saveOAuth2ClientRequest) { r.ClientID = "bad id!" }, false},
		{"password grant", func(r *saveOAuth2ClientRequest) { r.AuthorizedGrantTypes = "password" }, false},
		{"implicit grant", func(r *saveOAuth2ClientRequest) { r.AuthorizedGrantTypes = "implicit" }, false},
		{"wildcard redirect", func(r *saveOAuth2ClientRequest) { r.RedirectURIs = "https://*.example.com/cb" }, false},
		{"auto approve out of scope", func(r *saveOAuth2ClientRequest) { r.AutoApproveScopes = "user_info,admin" }, false},
		{"access ttl too short", func(r *saveOAuth2ClientRequest) { r.AccessTokenValiditySeconds = 10 }, false},
		{"refresh ttl too long", func(r *saveOAuth2ClientRequest) { r.RefreshTokenValiditySeconds = 99999999 }, false},
		{"client credentials without authorities", func(r *saveOAuth2ClientRequest) {
			r.AuthorizedGrantTypes = "client_credentials"
		}, false},
		{"client credentials with authorities", func(r *saveOAuth2ClientRequest) {
			r.AuthorizedGrantTypes = "client_credentials"
			r.Authorities = "system:config:query"
		}, true},
		{"authorization code without secret on create", func(r *saveOAuth2ClientRequest) {
			r.Secret = ""
		}, false},
		{"refresh token only without secret", func(r *saveOAuth2ClientRequest) {
			r.Secret = ""
			r.AuthorizedGrantTypes = "refresh_token"
			r.RedirectURIs = ""
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := valid()
			tc.mutate(&req)
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/system/oauth2-clients", nil)
			got := validateOAuth2ClientInput(w, r, &req, true, false)
			if got != tc.ok {
				t.Fatalf("valid = %v, want %v (body %s)", got, tc.ok, w.Body.String())
			}
		})
	}

	// The built-in default client keeps an empty secret but must remain editable.
	builtin := valid()
	builtin.ClientID = "default"
	builtin.Secret = ""
	if !validateOAuth2ClientInput(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/api/system/oauth2-clients/1", nil), &builtin, false, true) {
		t.Fatal("builtin default client should be editable without a secret")
	}
}

func TestOAuth2MachineTokenAndAuthorityGuard(t *testing.T) {
	manager := security.NewTokenManager("test-secret", "dragz", 900, 604800)
	token, _, err := manager.IssueMachineAccess("worker", "system:config:query", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := manager.ValidateAccess(token)
	if err != nil {
		t.Fatalf("validate machine token: %v", err)
	}
	if claims.UserID != 0 || claims.ClientID != "worker" || claims.Authorities != "system:config:query" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.Scopes != "" {
		t.Fatalf("machine token should not carry user scopes: %+v", claims)
	}

	machineCtx := ctxkey.WithOAuth2Client(context.Background(), ctxkey.OAuth2ClientContext{
		ClientID: "worker", Authorities: "system:config:query",
	})
	nextCalled := false
	next := func(http.ResponseWriter, *http.Request) { nextCalled = true }

	// Allowed permission on a non-platform route.
	requireOAuth2Authority(plugin.Route{Permission: "system:config:query"}, next)(
		httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/system/configs", nil).WithContext(machineCtx))
	if !nextCalled {
		t.Fatal("expected allowed machine route to reach the handler")
	}

	// Denied: platform route, even with a matching permission code.
	nextCalled = false
	rec := httptest.NewRecorder()
	requireOAuth2Authority(plugin.Route{Platform: true, Permission: "system:config:query"}, next)(
		rec, httptest.NewRequest(http.MethodGet, "/api/system/configs", nil).WithContext(machineCtx))
	if nextCalled || rec.Code != http.StatusForbidden {
		t.Fatalf("platform route should be denied: status %d, called %v", rec.Code, nextCalled)
	}

	// Denied: user-mode route with no permission code.
	nextCalled = false
	rec = httptest.NewRecorder()
	requireOAuth2Authority(plugin.Route{}, next)(
		rec, httptest.NewRequest(http.MethodGet, "/api/oauth2/user-info", nil).WithContext(machineCtx))
	if nextCalled || rec.Code != http.StatusForbidden {
		t.Fatalf("user-mode route should be denied: status %d, called %v", rec.Code, nextCalled)
	}

	// User sessions pass through untouched.
	nextCalled = false
	requireOAuth2Authority(plugin.Route{}, next)(
		httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/auth/profile", nil))
	if !nextCalled {
		t.Fatal("expected user request to pass through")
	}
}

func TestOAuth2AuthorizeParseVariants(t *testing.T) {
	form := httptest.NewRequest(http.MethodPost, "/api/oauth2/token",
		strings.NewReader("grant_type=authorization_code&code=abc&redirect_uri=https%3A%2F%2Fapp.example.com%2Fcb"))
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	form.SetBasicAuth("portal", "s3cr3t")
	req, clientID, secret, ok := oauth2ParseTokenRequest(form)
	if !ok || req.GrantType != "authorization_code" || req.Code != "abc" || clientID != "portal" || secret != "s3cr3t" {
		t.Fatalf("form parse: %+v %q %q %v", req, clientID, secret, ok)
	}

	jsonReq := httptest.NewRequest(http.MethodPost, "/api/oauth2/token",
		strings.NewReader(`{"grant_type":"refresh_token","refresh_token":"r1","client_id":"portal","client_secret":"s3cr3t"}`))
	jsonReq.Header.Set("Content-Type", "application/json")
	req, clientID, secret, ok = oauth2ParseTokenRequest(jsonReq)
	if !ok || req.GrantType != "refresh_token" || req.RefreshToken != "r1" || clientID != "portal" || secret != "s3cr3t" {
		t.Fatalf("json parse: %+v %q %q %v", req, clientID, secret, ok)
	}
}
