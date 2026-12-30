package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/pkg/ctxkey"
)

// optionalCurrentUserID resolves the signed-in user from a Bearer token when
// one is present, without rejecting the request. It is for public endpoints
// (e.g. starting an OAuth flow) that behave differently for a signed-in user
// but must stay usable anonymously. A bad or absent token yields (0, false).
func optionalCurrentUserID(ctx *app.Context, r *http.Request) (uint64, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) < 8 || !strings.EqualFold(header[:7], "Bearer ") {
		return 0, false
	}
	claims, err := ctx.Tokens.ValidateAccess(strings.TrimSpace(header[7:]))
	if err != nil {
		return 0, false
	}
	user, err := ctx.Auth.FindUserByID(r.Context(), claims.UserID)
	if err != nil || !user.Enabled || user.TokenVersion != claims.TokenVersion {
		return 0, false
	}
	return user.ID, true
}

func authenticate(ctx *app.Context, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(header) < 8 || !strings.EqualFold(header[:7], "Bearer ") {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
			return
		}
		value := strings.TrimSpace(header[7:])
		claims, err := ctx.Tokens.ValidateAccess(value)
		if err != nil {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
			return
		}
		// client_credentials machine tokens have uid = 0 and no user row.
		// Their client identity and authority whitelist are enforced by the
		// guard middleware after tenant resolution.
		if claims.ClientID != "" {
			if claims.UserID != 0 || strings.TrimSpace(claims.Authorities) == "" {
				fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
				return
			}
			request := withClaimedTenant(r, 0, claims.ClientID, 0)
			request = request.WithContext(ctxkey.WithOAuth2Scopes(request.Context(), claims.Scopes))
			request = request.WithContext(ctxkey.WithOAuth2Client(request.Context(), ctxkey.OAuth2ClientContext{
				ClientID: claims.ClientID, Authorities: claims.Authorities, Scopes: claims.Scopes,
			}))
			next(w, request)
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), claims.UserID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		if !user.Enabled || user.TokenVersion != claims.TokenVersion {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
			return
		}
		request := withClaimedTenant(r, claims.UserID, claims.Username, claims.TenantID)
		request = request.WithContext(ctxkey.WithOAuth2Scopes(request.Context(), claims.Scopes))
		if claims.ImpersonationID != 0 {
			// AUDIT-TENANT-004: the tenant resolve re-checks this grant on
			// every request, so revoking the row cuts the token immediately.
			request = request.WithContext(ctxkey.WithImpersonationID(request.Context(), claims.ImpersonationID))
		}
		request = request.WithContext(ctxkey.WithMustChangePassword(request.Context(), user.MustChangePassword))
		next(w, request)
	}
}
