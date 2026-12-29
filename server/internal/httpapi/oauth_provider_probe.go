package httpapi

import (
	"context"
	"net/http"
	"strings"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/store"
	"dragz-admin/server/platform/oauth"
)

// oauthProviderTestCheck is one probe result returned by the "test connection"
// button on the auth-provider page. Key is a stable i18n label; Detail carries
// technical context (HTTP status, error text).
type oauthProviderTestCheck struct {
	Key    string `json:"key"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// testAuthProviderHandler runs the non-destructive endpoint reachability probe
// against a saved provider. It never exchanges a user code, so it cannot verify
// the client secret against the provider.
func testAuthProviderHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		providers, err := ctx.Auth.ListAuthProviders(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_list_failed")
			return
		}
		var provider *store.AuthProvider
		for i := range providers {
			if providers[i].ID == id {
				candidate := providers[i]
				provider = &candidate
				break
			}
		}
		if provider == nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.oauth_provider_unavailable")
			return
		}
		if provider.UserType == oauth.UserTypeMember {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_member_test")
			return
		}
		check := runOAuthProviderReachability(r.Context(), *provider, ctx.Config.AllowDevSecrets)
		ok(w, r, map[string]any{"ok": check.OK, "checks": []oauthProviderTestCheck{check}})
	}
}

// runOAuthProviderReachability probes the effective authorize + token endpoints
// of a provider. URL policy and credential shape are validated when the
// provider is saved, so the connection test only checks reachability.
func runOAuthProviderReachability(ctx context.Context, provider store.AuthProvider, allowPrivate bool) oauthProviderTestCheck {
	result := oauthProviderTestCheck{Key: "reachability", OK: true}
	defaults, _ := defaultEndpointsFor(provider.ProviderType)
	targets := []string{
		endpointOr(provider.AuthorizationURL, defaults.AuthorizeURL),
		endpointOr(provider.TokenURL, defaults.TokenURL),
	}
	for _, target := range targets {
		if strings.TrimSpace(target) == "" {
			continue
		}
		// An unauthenticated GET that returns any HTTP status below 500 counts
		// as reachable: token endpoints routinely answer 400/401/405 to a bare
		// GET, which still proves DNS, TLS and routing work.
		if passed, probeDetail := oauth.ProbeEndpoint(ctx, target, allowPrivate); !passed {
			result.OK, result.Detail = false, probeDetail
			break
		}
	}
	return result
}
