package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"dragz-admin/server/internal/app"
	apierrors "dragz-admin/server/internal/pkg/errors"
	"dragz-admin/server/internal/security"
	"dragz-admin/server/internal/store"
)

const (
	oauth2ClientIDPattern  = `^[a-zA-Z0-9_-]{2,64}$`
	oauth2ScopePattern     = `^[a-z0-9_.:-]{1,64}$`
	oauth2AuthorityPattern = `^[a-z0-9_.:-]{1,128}$`
	oauth2CodeTTL          = 5 * time.Minute
	oauth2ConfirmPath      = "/oauth2/authorize"
	oauth2DefaultClientID  = "default"
)

var (
	oauth2ClientIDRE  = regexp.MustCompile(oauth2ClientIDPattern)
	oauth2ScopeRE     = regexp.MustCompile(oauth2ScopePattern)
	oauth2AuthorityRE = regexp.MustCompile(oauth2AuthorityPattern)
)

// ---- validation helpers ----

func oauth2SplitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func oauth2CSVSet(value string) map[string]bool {
	set := make(map[string]bool)
	for _, item := range oauth2SplitCSV(value) {
		set[item] = true
	}
	return set
}

func oauth2HasCSV(value, item string) bool {
	return oauth2CSVSet(value)[item]
}

func oauth2AllIn(set, subset map[string]bool) bool {
	for item := range subset {
		if !set[item] {
			return false
		}
	}
	return true
}

// oauth2ScopesAllow enforces a client's scope allowlist. An empty allowlist
// means unrestricted (no scope configured on the OAuth2 client), while a
// non-empty one requires every requested scope to be listed.
func oauth2ScopesAllow(allowedCSV, requestedCSV string) bool {
	if strings.TrimSpace(allowedCSV) == "" {
		return true
	}
	return oauth2AllIn(oauth2CSVSet(allowedCSV), oauth2CSVSet(requestedCSV))
}

func oauth2SortedCSV(set map[string]bool) string {
	items := make([]string, 0, len(set))
	for item := range set {
		items = append(items, item)
	}
	sort.Strings(items)
	return strings.Join(items, ",")
}

func oauth2RedirectValid(redirect, allowlist string) bool {
	redirect = strings.TrimSpace(redirect)
	if redirect == "" || strings.ContainsAny(redirect, "*?#") {
		return false
	}
	parsed, err := url.Parse(redirect)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return false
	}
	for _, allowed := range oauth2SplitCSV(allowlist) {
		if redirect == allowed {
			return true
		}
	}
	return false
}

type saveOAuth2ClientRequest struct {
	ClientID                    string `json:"clientId"`
	Secret                      string `json:"secret"`
	Logo                        string `json:"logo"`
	Description                 string `json:"description"`
	Status                      *bool  `json:"status"`
	UserType                    string `json:"userType"`
	AuthorizedGrantTypes        string `json:"authorizedGrantTypes"`
	RedirectURIs                string `json:"redirectUris"`
	Scopes                      string `json:"scopes"`
	AutoApproveScopes           string `json:"autoApproveScopes"`
	Authorities                 string `json:"authorities"`
	AccessTokenValiditySeconds  int32  `json:"accessTokenValiditySeconds"`
	RefreshTokenValiditySeconds int32  `json:"refreshTokenValiditySeconds"`
}

func validateOAuth2ClientInput(w http.ResponseWriter, r *http.Request, req *saveOAuth2ClientRequest, creating, builtin bool) bool {
	req.ClientID = strings.TrimSpace(req.ClientID)
	req.Logo = strings.TrimSpace(req.Logo)
	req.Description = strings.TrimSpace(req.Description)
	req.UserType = strings.TrimSpace(req.UserType)
	req.AuthorizedGrantTypes = oauth2SortedCSV(oauth2CSVSet(req.AuthorizedGrantTypes))
	req.RedirectURIs = strings.TrimSpace(req.RedirectURIs)
	req.Scopes = oauth2SortedCSV(oauth2CSVSet(req.Scopes))
	req.AutoApproveScopes = oauth2SortedCSV(oauth2CSVSet(req.AutoApproveScopes))
	req.Authorities = oauth2SortedCSV(oauth2CSVSet(req.Authorities))

	reject := func(key string) bool {
		fail(w, r, http.StatusBadRequest, 40001, key)
		return false
	}
	if creating && !oauth2ClientIDRE.MatchString(req.ClientID) {
		return reject("errors.oauth2_client_id_invalid")
	}
	if creating && req.ClientID == oauth2DefaultClientID {
		return reject("errors.oauth2_client_id_reserved")
	}
	if len(req.Logo) > 512 || len(req.Description) > 512 {
		return reject("errors.oauth2_client_field_too_long")
	}
	if req.UserType != "admin" && req.UserType != "member" && req.UserType != "both" {
		return reject("errors.oauth2_client_user_type_invalid")
	}
	grants := oauth2CSVSet(req.AuthorizedGrantTypes)
	if len(grants) == 0 {
		return reject("errors.oauth2_client_grants_required")
	}
	for grant := range grants {
		if grant != "authorization_code" && grant != "refresh_token" && grant != "client_credentials" {
			return reject("errors.oauth2_client_grant_not_allowed")
		}
	}
	if grants["authorization_code"] {
		for _, redirect := range oauth2SplitCSV(req.RedirectURIs) {
			if !oauth2RedirectValid(redirect, req.RedirectURIs) {
				return reject("errors.oauth2_redirect_uri_invalid")
			}
		}
	}
	// Scopes are optional (matching Yudao's OAuth2 client config): when empty,
	// the client is not restricted to a scope allowlist.
	for scope := range oauth2CSVSet(req.Scopes) {
		if !oauth2ScopeRE.MatchString(scope) {
			return reject("errors.oauth2_scope_invalid")
		}
	}
	if !oauth2AllIn(oauth2CSVSet(req.Scopes), oauth2CSVSet(req.AutoApproveScopes)) {
		return reject("errors.oauth2_auto_approve_out_of_scope")
	}
	for authority := range oauth2CSVSet(req.Authorities) {
		if !oauth2AuthorityRE.MatchString(authority) {
			return reject("errors.oauth2_authority_invalid")
		}
	}
	if req.AccessTokenValiditySeconds < 60 || req.AccessTokenValiditySeconds > 86400 {
		return reject("errors.oauth2_access_validity_invalid")
	}
	if req.RefreshTokenValiditySeconds < 300 || req.RefreshTokenValiditySeconds > 7776000 {
		return reject("errors.oauth2_refresh_validity_invalid")
	}
	if grants["client_credentials"] && (req.Secret == "" || req.Authorities == "") {
		return reject("errors.oauth2_client_credentials_requires_secret")
	}
	// The built-in default client has an empty secret by design (internal-only
	// lifetimes); operators must still be able to edit its validity and scopes.
	// Any other client enabling authorization_code or client_credentials needs
	// a secret (client_credentials also requires authorities above).
	if grants["authorization_code"] && req.Secret == "" && !builtin {
		return reject("errors.oauth2_authorization_code_requires_secret")
	}
	return true
}

func clientInputFromRequest(req saveOAuth2ClientRequest, encryptedSecret string) store.SaveOAuth2ClientInput {
	return store.SaveOAuth2ClientInput{
		ClientID: req.ClientID, Secret: encryptedSecret,
		Logo: req.Logo, Description: req.Description, Status: *req.Status,
		UserType: req.UserType, AuthorizedGrantTypes: req.AuthorizedGrantTypes,
		RedirectURIs: req.RedirectURIs, Scopes: req.Scopes,
		AutoApproveScopes: req.AutoApproveScopes, Authorities: req.Authorities,
		AccessTokenValiditySeconds:  req.AccessTokenValiditySeconds,
		RefreshTokenValiditySeconds: req.RefreshTokenValiditySeconds,
	}
}

func writeOAuth2SettingsError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrOAuth2ClientProtected):
		fail(w, r, http.StatusConflict, apierrors.CodeProtected, "errors.oauth2_client_protected")
	case errors.Is(err, store.ErrInUse):
		fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.oauth2_client_in_use")
	case errors.Is(err, store.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.oauth2_client_not_found")
	case errors.Is(err, store.ErrDuplicateEntry):
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.oauth2_client_duplicate")
	default:
		fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
	}
}

// ---- platform console handlers ----

func listOAuth2ClientsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListOAuth2Clients(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		for i := range items {
			items[i].Secret = decryptForEdit(ctx, items[i].Secret)
		}
		ok(w, r, items)
	}
}

func createOAuth2ClientHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveOAuth2ClientRequest
		if !decode(w, r, &req) || !validateOAuth2ClientInput(w, r, &req, true, false) {
			return
		}
		if req.Status == nil {
			enabled := true
			req.Status = &enabled
		}
		secret, err := ctx.Secrets.Encrypt(req.Secret)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		id, err := ctx.Auth.CreateOAuth2Client(r.Context(), clientInputFromRequest(req, secret))
		if err != nil {
			writeOAuth2SettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateOAuth2ClientHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.oauth2_client_id_invalid")
			return
		}
		existing, err := ctx.Auth.GetOAuth2ClientByID(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.oauth2_client_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		var req saveOAuth2ClientRequest
		if !decode(w, r, &req) {
			return
		}
		req.ClientID = existing.ClientID
		if !validateOAuth2ClientInput(w, r, &req, false, existing.Builtin) {
			return
		}
		if req.Status == nil {
			enabled := existing.Status
			req.Status = &enabled
		}
		secret, err := ctx.Secrets.Encrypt(req.Secret)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if err := ctx.Auth.UpdateOAuth2Client(r.Context(), id, clientInputFromRequest(req, secret)); err != nil {
			writeOAuth2SettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateOAuth2ClientStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.oauth2_client_id_invalid")
			return
		}
		var req updateEnabledRequest
		if !decode(w, r, &req) {
			return
		}
		if err := ctx.Auth.UpdateOAuth2ClientStatus(r.Context(), id, req.Enabled); err != nil {
			writeOAuth2SettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func deleteOAuth2ClientHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.oauth2_client_id_invalid")
			return
		}
		client, err := ctx.Auth.GetOAuth2ClientByID(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.oauth2_client_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if client.Builtin {
			fail(w, r, http.StatusConflict, apierrors.CodeProtected, "errors.oauth2_client_protected")
			return
		}
		count, err := ctx.Auth.CountOAuth2ClientTokens(r.Context(), client.ClientID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if count > 0 {
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.oauth2_client_in_use")
			return
		}
		if err := ctx.Auth.DeleteOAuth2Client(r.Context(), id); err != nil {
			writeOAuth2SettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// ---- OAuth2 authorization endpoint (public / browser) ----

type oauth2AuthorizeRequest struct {
	ResponseType string `json:"responseType"`
	ClientID     string `json:"clientId"`
	RedirectURI  string `json:"redirectUri"`
	Scope        string `json:"scope"`
	State        string `json:"state"`
}

type oauth2ApproveRequest struct {
	oauth2AuthorizeRequest
	Approved bool `json:"approved"`
}

func writeOAuth2Error(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error": code, "error_description": description,
	})
}

func oauth2ValidateAuthorize(ctx *app.Context, w http.ResponseWriter, r *http.Request, req oauth2AuthorizeRequest) (store.OAuth2Client, map[string]bool, bool) {
	if req.ResponseType != "code" {
		writeOAuth2Error(w, http.StatusBadRequest, "unsupported_response_type", "response_type must be code")
		return store.OAuth2Client{}, nil, false
	}
	client, err := ctx.Auth.GetOAuth2ClientByClientID(r.Context(), strings.TrimSpace(req.ClientID))
	if errors.Is(err, sql.ErrNoRows) {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_client", "unknown authorization client")
		return store.OAuth2Client{}, nil, false
	}
	if err != nil {
		writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "client lookup failed")
		return store.OAuth2Client{}, nil, false
	}
	if !client.Status || client.Secret == "" || !oauth2HasCSV(client.AuthorizedGrantTypes, "authorization_code") {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_client", "disabled authorization client")
		return store.OAuth2Client{}, nil, false
	}
	if !oauth2RedirectValid(req.RedirectURI, client.RedirectURIs) {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri is not in the client allowlist")
		return store.OAuth2Client{}, nil, false
	}
	requested := oauth2CSVSet(req.Scope)
	if len(requested) == 0 {
		requested = map[string]bool{"user_info": true}
	}
	if !oauth2ScopesAllow(client.Scopes, oauth2SortedCSV(requested)) {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_scope", "scope exceeds the client configuration")
		return store.OAuth2Client{}, nil, false
	}
	return client, requested, true
}

func oauth2IssueCode(ctx *app.Context, r *http.Request, client store.OAuth2Client, userID uint64, redirectURI string, scopes map[string]bool, state string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	code := base64.RawURLEncoding.EncodeToString(buf)
	userType := client.UserType
	if userType == "both" {
		userType = "admin"
	}
	err := ctx.Auth.InsertOAuth2Code(r.Context(), security.HashOpaqueToken(code), client.ClientID,
		userID, userType, strings.TrimSpace(redirectURI),
		oauth2SortedCSV(scopes), state, time.Now().Add(oauth2CodeTTL))
	return code, err
}

func oauth2AuthorizeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		req := oauth2AuthorizeRequest{
			ResponseType: q.Get("response_type"), ClientID: q.Get("client_id"),
			RedirectURI: q.Get("redirect_uri"), Scope: q.Get("scope"), State: q.Get("state"),
		}
		client, scopes, valid := oauth2ValidateAuthorize(ctx, w, r, req)
		if !valid {
			return
		}
		// An API caller that already carries a Bearer token and whose scopes
		// are all auto-approved can complete the redirect in one hop. Browser
		// navigations go through the SPA confirmation page, which holds the
		// session token and calls POST /api/oauth2/authorize.
		if userID, ok := optionalCurrentUserID(ctx, r); ok && oauth2AllIn(oauth2CSVSet(client.AutoApproveScopes), scopes) {
			code, err := oauth2IssueCode(ctx, r, client, userID, req.RedirectURI, scopes, req.State)
			if err != nil {
				writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "authorization code issue failed")
				return
			}
			target, _ := url.Parse(req.RedirectURI)
			values := target.Query()
			values.Set("code", code)
			if req.State != "" {
				values.Set("state", req.State)
			}
			target.RawQuery = values.Encode()
			http.Redirect(w, r, target.String(), http.StatusFound)
			return
		}
		http.Redirect(w, r, oauth2ConfirmPath+"?"+r.URL.RawQuery, http.StatusFound)
	}
}

func oauth2ApproveHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, authenticated := optionalCurrentUserID(ctx, r)
		if !authenticated {
			writeOAuth2Error(w, http.StatusUnauthorized, "invalid_token", "sign in before approving")
			return
		}
		var req oauth2ApproveRequest
		if !decode(w, r, &req) {
			return
		}
		client, scopes, valid := oauth2ValidateAuthorize(ctx, w, r, req.oauth2AuthorizeRequest)
		if !valid {
			return
		}
		autoApprove := oauth2AllIn(oauth2CSVSet(client.AutoApproveScopes), scopes)
		if !req.Approved && !autoApprove {
			writeOAuth2Error(w, http.StatusForbidden, "access_denied", "authorization was declined")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil || !user.Enabled {
			writeOAuth2Error(w, http.StatusForbidden, "access_denied", "account unavailable")
			return
		}
		code, err := oauth2IssueCode(ctx, r, client, userID, req.RedirectURI, scopes, req.State)
		if err != nil {
			writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "authorization code issue failed")
			return
		}
		target, _ := url.Parse(strings.TrimSpace(req.RedirectURI))
		values := target.Query()
		values.Set("code", code)
		if req.State != "" {
			values.Set("state", req.State)
		}
		target.RawQuery = values.Encode()
		ok(w, r, map[string]string{"redirect": target.String()})
	}
}

// ---- OAuth2 token / user-info / revoke endpoints ----

type oauth2TokenRequest struct {
	GrantType    string `json:"grant_type"`
	Code         string `json:"code"`
	RedirectURI  string `json:"redirect_uri"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

func oauth2ParseTokenRequest(r *http.Request) (oauth2TokenRequest, string, string, bool) {
	var req oauth2TokenRequest
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return req, "", "", false
		}
	} else {
		if err := r.ParseForm(); err != nil {
			return req, "", "", false
		}
		req.GrantType = r.PostForm.Get("grant_type")
		req.Code = r.PostForm.Get("code")
		req.RedirectURI = r.PostForm.Get("redirect_uri")
		req.RefreshToken = r.PostForm.Get("refresh_token")
		req.Scope = r.PostForm.Get("scope")
		req.ClientID = r.PostForm.Get("client_id")
		req.ClientSecret = r.PostForm.Get("client_secret")
	}
	clientID, secret := req.ClientID, req.ClientSecret
	if user, pass, ok := r.BasicAuth(); ok {
		// RFC 6749 §2.3.1 requires form-urlencoded decoding of Basic credentials.
		if decoded, err := url.QueryUnescape(user); err == nil {
			clientID = decoded
		} else {
			clientID = user
		}
		if decoded, err := url.QueryUnescape(pass); err == nil {
			secret = decoded
		} else {
			secret = pass
		}
	}
	return req, strings.TrimSpace(clientID), secret, true
}

func oauth2AuthenticateClient(ctx *app.Context, w http.ResponseWriter, r *http.Request, clientID, secret, grant string) (store.OAuth2Client, bool) {
	client, err := ctx.Auth.GetOAuth2ClientByClientID(r.Context(), clientID)
	if errors.Is(err, sql.ErrNoRows) {
		writeOAuth2Error(w, http.StatusUnauthorized, "invalid_client", "unknown client")
		return store.OAuth2Client{}, false
	}
	if err != nil {
		writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "client lookup failed")
		return store.OAuth2Client{}, false
	}
	if !client.Status || client.Secret == "" || !oauth2HasCSV(client.AuthorizedGrantTypes, grant) {
		writeOAuth2Error(w, http.StatusUnauthorized, "invalid_client", "disabled client or grant not allowed")
		return store.OAuth2Client{}, false
	}
	plaintext := decryptForEdit(ctx, client.Secret)
	if plaintext == "" || subtle.ConstantTimeCompare([]byte(plaintext), []byte(secret)) != 1 {
		writeOAuth2Error(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		return store.OAuth2Client{}, false
	}
	return client, true
}

func writeOAuth2TokenResponse(w http.ResponseWriter, accessToken, tokenType string, expiresIn int64, refreshToken, scopes string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token":  accessToken,
		"token_type":    tokenType,
		"expires_in":    expiresIn,
		"refresh_token": refreshToken,
		"scope":         scopes,
	})
}

// defaultOAuth2Client loads the built-in internal client that backs first-party
// sign-in. Falling back to YAML lifetimes keeps bootstrapping working before
// migrations run; scopes default to user_info so tokens issued by sign-in carry
// the same OAuth2 scope set as authorization-code grants.
func defaultOAuth2Client(ctx *app.Context) store.OAuth2Client {
	client := store.OAuth2Client{
		ClientID:                    oauth2DefaultClientID,
		Status:                      true,
		Scopes:                      "user_info",
		AccessTokenValiditySeconds:  int32(ctx.Config.AccessExpire),
		RefreshTokenValiditySeconds: int32(ctx.Config.RefreshExpire),
		Builtin:                     true,
	}
	if ctx.Auth == nil {
		return client
	}
	row, err := ctx.Auth.GetOAuth2ClientByClientID(context.Background(), oauth2DefaultClientID)
	if err != nil {
		return client
	}
	if row.AccessTokenValiditySeconds > 0 {
		client.AccessTokenValiditySeconds = row.AccessTokenValiditySeconds
	}
	if row.RefreshTokenValiditySeconds > 0 {
		client.RefreshTokenValiditySeconds = row.RefreshTokenValiditySeconds
	}
	if strings.TrimSpace(row.Scopes) != "" {
		client.Scopes = row.Scopes
	}
	return client
}

// issueInternalSession mints the first-party sign-in pair through the same
// OAuth2 issuance path as /api/oauth2/token: same sys_refresh_token row,
// client_id = default, scopes from the default client, and the same sid-bearing
// access JWT. No client secret or authorization-code round trip is involved.
func issueInternalSession(ctx *app.Context, r *http.Request, userID uint64, username string, tokenVersion int64, tenantID uint64, loginMethod, deviceID, deviceName string) (security.Pair, error) {
	client := defaultOAuth2Client(ctx)
	return issueOAuth2Pair(ctx, r, store.User{
		ID: userID, Username: username, TokenVersion: tokenVersion,
	}, tenantID, client, client.Scopes, loginMethod, deviceID, deviceName)
}

func issueOAuth2Pair(ctx *app.Context, r *http.Request, user store.User, tenantID uint64, client store.OAuth2Client, scopes, loginMethod, deviceID, deviceName string) (security.Pair, error) {
	accessTTL := time.Duration(client.AccessTokenValiditySeconds) * time.Second
	refreshTTL := time.Duration(client.RefreshTokenValiditySeconds) * time.Second
	pair, err := ctx.Tokens.IssueWithTTL(user.ID, user.Username, user.TokenVersion, tenantID, 0, accessTTL, refreshTTL)
	if err != nil {
		return security.Pair{}, err
	}
	sessionID, err := ctx.Auth.SaveOAuth2RefreshToken(r.Context(), user.ID, tenantID, pair.RefreshHash,
		pair.RefreshFamilyID, client.ClientID, scopes, loginMethod,
		deviceID, deviceName, clientIP(r), r.UserAgent(), pair.RefreshExpiresAt)
	if err != nil {
		return security.Pair{}, err
	}
	if err := bindAccessSession(ctx, &pair, user.ID, user.Username, user.TokenVersion, tenantID, sessionID); err != nil {
		return security.Pair{}, err
	}
	return pair, nil
}

func oauth2TokenHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, clientID, secret, parsed := oauth2ParseTokenRequest(r)
		if !parsed {
			writeOAuth2Error(w, http.StatusBadRequest, "invalid_request", "malformed token request")
			return
		}
		grant := strings.TrimSpace(req.GrantType)
		client, valid := oauth2AuthenticateClient(ctx, w, r, clientID, secret, grant)
		if !valid {
			return
		}
		switch grant {
		case "authorization_code":
			oauth2CodeGrant(ctx, r, w, req, client)
		case "refresh_token":
			oauth2RefreshGrant(ctx, r, w, req, client)
		case "client_credentials":
			ttl := time.Duration(client.AccessTokenValiditySeconds) * time.Second
			access, _, err := ctx.Tokens.IssueMachineAccess(client.ClientID, client.Authorities, ttl)
			if err != nil {
				writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "token issue failed")
				return
			}
			writeOAuth2TokenResponse(w, access, "Bearer", int64(ttl.Seconds()), "", "")
		default:
			writeOAuth2Error(w, http.StatusBadRequest, "unsupported_grant_type", "grant_type is not supported")
		}
	}
}

func oauth2CodeGrant(ctx *app.Context, r *http.Request, w http.ResponseWriter, req oauth2TokenRequest, client store.OAuth2Client) {
	code := strings.TrimSpace(req.Code)
	if code == "" {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_request", "code is required")
		return
	}
	redirectURI := strings.TrimSpace(req.RedirectURI)
	record, err := ctx.Auth.ConsumeOAuth2Code(r.Context(), security.HashOpaqueToken(code), client.ClientID, redirectURI)
	if err != nil {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid, expired or already used")
		return
	}
	if !oauth2ScopesAllow(client.Scopes, record.Scopes) {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_scope", "scope exceeds the client configuration")
		return
	}
	user, err := ctx.Auth.FindUserByID(r.Context(), record.UserID)
	if err != nil || !user.Enabled {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "authorization subject is unavailable")
		return
	}
	tenantID, tenantErr := issueTenantID(r.Context(), ctx, user.ID)
	if tenantErr != nil || tenantID == 0 && !user.IsSuperAdmin {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "tenant could not be resolved")
		return
	}
	pair, err := issueOAuth2Pair(ctx, r, user, tenantID, client, record.Scopes, "oauth2:authorization_code", "", "")
	if err != nil {
		writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "token issue failed")
		return
	}
	writeOAuth2TokenResponse(w, pair.AccessToken, "Bearer",
		int64(time.Until(pair.AccessExpiresAt).Seconds()+0.5), pair.RefreshToken, record.Scopes)
}

func oauth2RefreshGrant(ctx *app.Context, r *http.Request, w http.ResponseWriter, req oauth2TokenRequest, client store.OAuth2Client) {
	refresh := strings.TrimSpace(req.RefreshToken)
	if refresh == "" {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
		return
	}
	session, err := ctx.Auth.FindOAuth2RefreshSession(r.Context(), security.HashOpaqueToken(refresh))
	if errors.Is(err, sql.ErrNoRows) {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "refresh_token is unknown")
		return
	}
	if err != nil {
		writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "session lookup failed")
		return
	}
	if session.ClientID != client.ClientID {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "refresh_token belongs to another client")
		return
	}
	if session.RevokedAt.Valid {
		_ = ctx.Auth.RevokeRefreshFamily(r.Context(), session.FamilyID, "refresh token reuse detected")
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "refresh_token was already rotated")
		return
	}
	if !session.ExpiresAt.After(time.Now()) {
		_ = ctx.Auth.RevokeRefreshToken(r.Context(), session.TokenHash, "expired")
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "refresh_token expired")
		return
	}
	user, err := ctx.Auth.FindUserByID(r.Context(), session.UserID)
	if err != nil || !user.Enabled {
		_ = ctx.Auth.RevokeRefreshFamily(r.Context(), session.FamilyID, "user disabled or missing")
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "account unavailable")
		return
	}
	tenantID, tenantErr := refreshTenantID(r.Context(), ctx, store.RefreshSession{
		ID: session.ID, UserID: session.UserID, TenantID: session.TenantID,
	})
	if tenantErr != nil || tenantID == 0 && !user.IsSuperAdmin {
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "tenant could not be resolved")
		return
	}
	accessTTL := time.Duration(client.AccessTokenValiditySeconds) * time.Second
	refreshTTL := time.Duration(client.RefreshTokenValiditySeconds) * time.Second
	pair, err := ctx.Tokens.IssueWithTTL(user.ID, session.Username, user.TokenVersion, tenantID, 0, accessTTL, refreshTTL)
	if err != nil {
		writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "token issue failed")
		return
	}
	pair.RefreshFamilyID = session.FamilyID
	loginMethod := "oauth2:refresh_token"
	sessionID, err := ctx.Auth.RotateOAuth2RefreshToken(r.Context(), session.ID, user.ID, tenantID,
		pair.RefreshHash, pair.RefreshFamilyID, client.ClientID, session.Scopes, loginMethod,
		"", "", clientIP(r), r.UserAgent(), pair.RefreshExpiresAt)
	if err != nil {
		_ = ctx.Auth.RevokeRefreshFamily(r.Context(), session.FamilyID, "rotation failed")
		writeOAuth2Error(w, http.StatusBadRequest, "invalid_grant", "refresh_token rotation failed")
		return
	}
	if err := bindAccessSession(ctx, &pair, user.ID, session.Username, user.TokenVersion, tenantID, sessionID); err != nil {
		writeOAuth2Error(w, http.StatusInternalServerError, "server_error", "token issue failed")
		return
	}
	writeOAuth2TokenResponse(w, pair.AccessToken, "Bearer", int64(accessTTL.Seconds()), pair.RefreshToken, session.Scopes)
}

// oauth2UserInfoAllowed checks whether a live refresh session grants the
// user_info scope to the requesting user. User OAuth2 access tokens deliberately
// carry no scp claim (only client_credentials machine tokens do), so the session
// ledger is the single source of truth for granted scopes.
func oauth2UserInfoAllowed(session store.RefreshSession, userID uint64) bool {
	return !session.RevokedAt.Valid && session.UserID == userID &&
		oauth2HasCSV(session.Scopes, "user_info")
}

func oauth2UserInfoHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(header) < 8 || !strings.EqualFold(header[:7], "Bearer ") {
			writeOAuth2Error(w, http.StatusUnauthorized, "invalid_token", "bearer token required")
			return
		}
		claims, err := ctx.Tokens.ValidateAccess(strings.TrimSpace(header[7:]))
		if err != nil || claims.SessionID == 0 || claims.UserID == 0 {
			writeOAuth2Error(w, http.StatusUnauthorized, "invalid_token", "invalid session")
			return
		}
		session, err := ctx.Auth.FindRefreshSessionByID(r.Context(), claims.SessionID)
		if err != nil || session.RevokedAt.Valid || session.UserID != claims.UserID {
			writeOAuth2Error(w, http.StatusUnauthorized, "invalid_token", "invalid session")
			return
		}
		if !oauth2UserInfoAllowed(session, claims.UserID) {
			writeOAuth2Error(w, http.StatusForbidden, "insufficient_scope", "scope user_info is required")
			return
		}
		userID, ok := currentUserID(r.Context())
		if !ok {
			writeOAuth2Error(w, http.StatusUnauthorized, "invalid_token", "invalid session")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil || !user.Enabled {
			writeOAuth2Error(w, http.StatusUnauthorized, "invalid_token", "account unavailable")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sub":      strconv.FormatUint(user.ID, 10),
			"username": user.Username,
			"nickname": user.Nickname,
			"email":    user.Email,
			"mobile":   user.Mobile,
		})
	}
}

func oauth2RevokeTokenHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(header) < 8 || !strings.EqualFold(header[:7], "Bearer ") {
			writeOAuth2Error(w, http.StatusUnauthorized, "invalid_token", "bearer token required")
			return
		}
		claims, err := ctx.Tokens.ValidateAccess(strings.TrimSpace(header[7:]))
		if err != nil || claims.SessionID == 0 || claims.UserID == 0 {
			writeOAuth2Error(w, http.StatusBadRequest, "invalid_request", "no refresh session bound to this token")
			return
		}
		if err := ctx.Auth.RevokeSession(r.Context(), claims.SessionID, "oauth2_token_revoked"); err != nil {
			writeOAuth2Error(w, http.StatusBadRequest, "invalid_token", "session not found")
			return
		}
		_ = ctx.WS.KickUserEverywhere(claims.UserID)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
	}
}
