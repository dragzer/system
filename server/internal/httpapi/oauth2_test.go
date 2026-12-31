package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dragz-admin/server/internal/pkg/ctxkey"
	"dragz-admin/server/internal/plugin"
	"dragz-admin/server/internal/security"
	"dragz-admin/server/internal/store"
)

// The console list response (and the edit record built from it) is consumed by
// LoginConfigPage using camelCase keys. A PascalCase response leaves every cell
// blank and makes mapSubmitValues lose the client's status.
func TestOAuth2ClientJSONContract(t *testing.T) {
	now := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)
	client := store.OAuth2Client{
		ID:                          7,
		ClientID:                    "portal_app",
		Secret:                      "s3cr3t",
		Logo:                        "https://cdn.test/logo.png",
		Description:                 "内部使用",
		Status:                      false,
		UserType:                    "member",
		AuthorizedGrantTypes:        "authorization_code,refresh_token",
		RedirectURIs:                "https://portal.example.com/cb",
		Scopes:                      "user_info,openid",
		AutoApproveScopes:           "user_info",
		Authorities:                 "system:config:query",
		AccessTokenValiditySeconds:  900,
		RefreshTokenValiditySeconds: 604800,
		Builtin:                     false,
		CreatedAt:                   now,
		UpdatedAt:                   now,
	}
	raw, err := json.Marshal(client)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{
		"id", "clientId", "secret", "logo", "description", "status", "enabled", "userType",
		"authorizedGrantTypes", "redirectUris", "scopes", "autoApproveScopes",
		"authorities", "accessTokenValiditySeconds", "refreshTokenValiditySeconds",
		"builtin", "createdAt", "updatedAt",
	}
	if len(fields) != len(wantKeys) {
		t.Fatalf("field count = %d, want %d: %s", len(fields), len(wantKeys), raw)
	}
	for _, key := range wantKeys {
		if _, ok := fields[key]; !ok {
			t.Errorf("missing camelCase key %q in %s", key, raw)
		}
	}

	var req saveOAuth2ClientRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	if req.ClientID != "portal_app" || req.Secret != "s3cr3t" || req.Logo != client.Logo ||
		req.Description != "内部使用" || req.Status == nil || *req.Status ||
		req.UserType != "member" || req.AuthorizedGrantTypes != client.AuthorizedGrantTypes ||
		req.RedirectURIs != client.RedirectURIs || req.Scopes != client.Scopes ||
		req.AutoApproveScopes != client.AutoApproveScopes || req.Authorities != client.Authorities ||
		req.AccessTokenValiditySeconds != 900 || req.RefreshTokenValiditySeconds != 604800 {
		t.Fatalf("list record did not round-trip into save request: %+v", req)
	}
}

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
		{"empty scopes is optional", func(r *saveOAuth2ClientRequest) {
			r.Scopes = ""
			r.AutoApproveScopes = ""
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

func TestOAuth2ScopesAllow(t *testing.T) {
	cases := []struct {
		name      string
		allowed   string
		requested string
		want      bool
	}{
		{"empty allowlist is unrestricted", "", "user_info,openid", true},
		{"blank allowlist is unrestricted", "  ", "user_info", true},
		{"subset allowed", "user_info,openid", "user_info", true},
		{"out of scope rejected", "user_info", "user_info,admin", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := oauth2ScopesAllow(tc.allowed, tc.requested); got != tc.want {
				t.Fatalf("oauth2ScopesAllow(%q, %q) = %v, want %v", tc.allowed, tc.requested, got, tc.want)
			}
		})
	}
}
