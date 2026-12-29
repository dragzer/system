package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"dragz-admin/server/internal/store"
	"dragz-admin/server/platform/oauth"
)

// Provider adapters.
//
// Standard OAuth2 is the default flow: authorization-code + PKCE + Bearer
// userinfo; Apple additionally verifies the id_token against its JWKS.
// 微信 / 企业微信 / 钉钉 / 飞书 / Apple deviate enough from the RFC that a
// generic client cannot read them, so each gets a dedicated branch behind the
// same entry points:
//
//	buildOAuthAuthorizeURL — start handler, per-type query parameters
//	fetchOAuthProfile      — callback handler, token exchange + userinfo
//
// Endpoint URLs come from the provider row; the vendor defaults below apply
// when an operator leaves them empty (the admin UI prefills them too).

// Vendor constants and defaults live in platform/oauth so catalog, form
// validation and runtime adapters share one source of truth.
const (
	weChatAuthorizeDefault = oauth.WeChatAuthorizeDefault
	weChatTokenDefault     = oauth.WeChatTokenDefault
	weChatUserinfoDefault  = oauth.WeChatUserinfoDefault
	weChatScopeDefault     = oauth.WeChatScopeDefault

	dingTalkAuthorizeDefault = oauth.DingTalkAuthorizeDefault
	dingTalkTokenDefault     = oauth.DingTalkTokenDefault
	dingTalkUserinfoDefault  = oauth.DingTalkUserinfoDefault
	dingTalkScopeDefault     = oauth.DingTalkScopeDefault

	feiShuAuthorizeDefault = oauth.FeiShuAuthorizeDefault
	feiShuTokenDefault     = oauth.FeiShuTokenDefault
	feiShuUserinfoDefault  = oauth.FeiShuUserinfoDefault

	weComAuthorizeDefault  = oauth.WeComAuthorizeDefault
	weComTokenDefault      = oauth.WeComTokenDefault
	weComUserinfoDefault   = oauth.WeComUserinfoDefault
	weComUserDetailDefault = oauth.WeComUserDetailDefault

	appleAuthorizeDefault = oauth.AppleAuthorizeDefault
	appleTokenDefault     = oauth.AppleTokenDefault
	appleJWKSURL          = oauth.AppleJWKSURL
	appleIssuer           = oauth.AppleIssuer
	appleScopeDefault     = oauth.AppleScopeDefault

	gitLabAuthorizeDefault = oauth.GitLabAuthorizeDefault
	gitLabTokenDefault     = oauth.GitLabTokenDefault
	gitLabUserinfoDefault  = oauth.GitLabUserinfoDefault
	gitLabScopeDefault     = oauth.GitLabScopeDefault

	gitHubAuthorizeDefault = oauth.GitHubAuthorizeDefault
	gitHubTokenDefault     = oauth.GitHubTokenDefault
	gitHubUserinfoDefault  = oauth.GitHubUserinfoDefault
	gitHubScopeDefault     = oauth.GitHubScopeDefault

	googleAuthorizeDefault = oauth.GoogleAuthorizeDefault
	googleTokenDefault     = oauth.GoogleTokenDefault
	googleUserinfoDefault  = oauth.GoogleUserinfoDefault
	googleScopeDefault     = oauth.GoogleScopeDefault
)

type providerEndpoints = oauth.Endpoints

func defaultEndpointsFor(providerType string) (providerEndpoints, bool) {
	return oauth.DefaultEndpointsFor(providerType)
}

func endpointOr(configured, fallback string) string {
	return oauth.EndpointOr(configured, fallback)
}

// buildOAuthAuthorizeURL renders the redirect target for one provider. state
// is the anti-CSRF nonce; challenge is the PKCE S256 challenge (sent only by
// flows that actually support it); nonce is the OIDC replay nonce.
func buildOAuthAuthorizeURL(provider store.AuthProvider, state, challenge, nonce string) (string, error) {
	raw := strings.TrimSpace(provider.AuthorizationURL)
	defaults, _ := defaultEndpointsFor(provider.ProviderType)
	if raw == "" {
		raw = defaults.AuthorizeURL
	}
	if raw == "" {
		return "", errors.New("oauth authorize endpoint is not configured")
	}
	authorizationURL, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	query := authorizationURL.Query()
	scope := func(fallback string) string {
		if strings.TrimSpace(provider.Scopes) != "" {
			return strings.TrimSpace(provider.Scopes)
		}
		if fallback != "" {
			return fallback
		}
		return defaults.Scopes
	}
	switch provider.ProviderType {
	case "wechat":
		// 微信扫码: appid instead of client_id, no PKCE, fragment required by
		// the open-platform docs.
		query.Set("appid", provider.ClientID)
		query.Set("redirect_uri", provider.CallbackURL)
		query.Set("response_type", "code")
		query.Set("scope", scope(weChatScopeDefault))
		query.Set("state", state)
		authorizationURL.Fragment = "wechat_redirect"
	case "wecom":
		query.Set("login_type", "CorpApp")
		query.Set("appid", provider.ClientID)
		query.Set("agentid", provider.AgentID)
		query.Set("redirect_uri", provider.CallbackURL)
		query.Set("state", state)
	case "feishu":
		query.Set("app_id", provider.ClientID)
		query.Set("redirect_uri", provider.CallbackURL)
		query.Set("response_type", "code")
		query.Set("state", state)
	case "apple":
		query.Set("response_type", "code")
		query.Set("client_id", provider.ClientID)
		query.Set("redirect_uri", provider.CallbackURL)
		query.Set("scope", scope(appleScopeDefault))
		query.Set("response_mode", "form_post")
		query.Set("state", state)
		query.Set("nonce", nonce)
	default:
		query.Set("response_type", "code")
		query.Set("client_id", provider.ClientID)
		query.Set("redirect_uri", provider.CallbackURL)
		query.Set("scope", scope(""))
		query.Set("state", state)
		query.Set("code_challenge", challenge)
		query.Set("code_challenge_method", "S256")
		// Google echoes the nonce inside the id_token.
		if provider.ProviderType == "google" {
			query.Set("nonce", nonce)
		}
	}
	authorizationURL.RawQuery = query.Encode()
	return authorizationURL.String(), nil
}

// fetchOAuthProfile runs the token exchange and userinfo read for one
// provider and normalises the result.
func fetchOAuthProfile(ctx context.Context, provider store.AuthProvider, secret, code, verifier, nonce, userHint string, allowPrivate bool) (store.ExternalProfile, error) {
	switch provider.ProviderType {
	case "wechat":
		return fetchWeChatProfile(ctx, provider, secret, code, allowPrivate)
	case "wecom":
		return fetchWeComProfile(ctx, provider, secret, code, allowPrivate)
	case "dingtalk":
		return fetchDingTalkProfile(ctx, provider, secret, code, allowPrivate)
	case "feishu":
		return fetchFeiShuProfile(ctx, provider, secret, code, allowPrivate)
	case "apple":
		return fetchAppleProfile(ctx, provider, secret, code, nonce, userHint, allowPrivate)
	default:
		return fetchStandardProfile(ctx, provider, secret, code, verifier, allowPrivate)
	}
}

// fetchStandardProfile covers github / google / gitlab: exchange the code,
// then read the profile from userinfo over TLS.
func fetchStandardProfile(ctx context.Context, provider store.AuthProvider, secret, code, verifier string, allowPrivate bool) (store.ExternalProfile, error) {
	defaults, _ := defaultEndpointsFor(provider.ProviderType)
	tokenURL := endpointOr(provider.TokenURL, defaults.TokenURL)
	userInfoURL := endpointOr(provider.UserInfoURL, defaults.UserInfoURL)
	if tokenURL == "" {
		return store.ExternalProfile{}, errors.New("oauth token endpoint is not configured")
	}
	tokenResponse, err := exchangeOAuthCode(ctx, provider, tokenURL, secret, code, verifier, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	if tokenResponse.AccessToken == "" {
		return store.ExternalProfile{}, errors.New("oauth access token is missing")
	}
	if userInfoURL == "" {
		return store.ExternalProfile{}, errors.New("oauth userinfo endpoint is not configured")
	}
	return fetchExternalProfile(ctx, provider, userInfoURL, tokenResponse.AccessToken, allowPrivate)
}

func decodeJSONResponse(ctx context.Context, client *http.Client, request *http.Request) (map[string]any, error) {
	return oauth.DecodeJSONResponse(ctx, client, request)
}

// getEndpointJSON issues an authenticated GET and decodes the JSON envelope.
func getEndpointJSON(ctx context.Context, target string, headers map[string]string, allowPrivate bool) (map[string]any, error) {
	return oauth.GetEndpointJSON(ctx, target, headers, allowPrivate)
}

// weChatError reports the errcode/errmsg envelope that every 微信/企业微信
// endpoint uses instead of HTTP status codes.
func weChatError(values map[string]any) error {
	return oauth.WeChatError(values)
}

func fetchWeChatProfile(ctx context.Context, provider store.AuthProvider, secret, code string, allowPrivate bool) (store.ExternalProfile, error) {
	tokenURL, err := url.Parse(endpointOr(provider.TokenURL, weChatTokenDefault))
	if err != nil {
		return store.ExternalProfile{}, err
	}
	query := tokenURL.Query()
	query.Set("appid", provider.ClientID)
	query.Set("secret", secret)
	query.Set("code", code)
	query.Set("grant_type", "authorization_code")
	tokenURL.RawQuery = query.Encode()
	tokenValues, err := getEndpointJSON(ctx, tokenURL.String(), nil, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	if err := weChatError(tokenValues); err != nil {
		return store.ExternalProfile{}, err
	}
	accessToken := firstString(tokenValues, "access_token")
	openID := firstString(tokenValues, "openid")
	if accessToken == "" || openID == "" {
		return store.ExternalProfile{}, errors.New("wechat token response is missing access_token or openid")
	}

	infoURL, err := url.Parse(endpointOr(provider.UserInfoURL, weChatUserinfoDefault))
	if err != nil {
		return store.ExternalProfile{}, err
	}
	infoQuery := infoURL.Query()
	infoQuery.Set("access_token", accessToken)
	infoQuery.Set("openid", openID)
	infoURL.RawQuery = infoQuery.Encode()
	profileValues, err := getEndpointJSON(ctx, infoURL.String(), nil, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	if err := weChatError(profileValues); err != nil {
		return store.ExternalProfile{}, err
	}
	// snsapi_login has no email or mobile: the profile only carries the
	// nickname and avatar, and the union id (when the same open-platform
	// account serves several apps) is the stable cross-app identifier.
	raw := encodeRawProfile(profileValues)
	return store.ExternalProfile{
		ExternalUserID: firstString(profileValues, "unionid", "openid"),
		Username:       openID,
		Nickname:       firstString(profileValues, "nickname"),
		Email:          "",
		Mobile:         "",
		Avatar:         firstString(profileValues, "headimgurl"),
		RawJSON:        raw,
	}, nil
}

// fetchWeComProfile signs a 企业微信 member in. The authorize step carries
// corpid + agentid; the corp access token comes from corpid/corpsecret, and
// the code resolves to a member userid (or an external openid).
func fetchWeComProfile(ctx context.Context, provider store.AuthProvider, secret, code string, allowPrivate bool) (store.ExternalProfile, error) {
	tokenURL, err := url.Parse(endpointOr(provider.TokenURL, weComTokenDefault))
	if err != nil {
		return store.ExternalProfile{}, err
	}
	tokenQuery := tokenURL.Query()
	tokenQuery.Set("corpid", provider.ClientID)
	tokenQuery.Set("corpsecret", secret)
	tokenURL.RawQuery = tokenQuery.Encode()
	tokenValues, err := getEndpointJSON(ctx, tokenURL.String(), nil, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	if err := weChatError(tokenValues); err != nil {
		return store.ExternalProfile{}, err
	}
	accessToken := firstString(tokenValues, "access_token")
	if accessToken == "" {
		return store.ExternalProfile{}, errors.New("wecom token response is missing access_token")
	}

	infoURL, err := url.Parse(endpointOr(provider.UserInfoURL, weComUserinfoDefault))
	if err != nil {
		return store.ExternalProfile{}, err
	}
	infoQuery := infoURL.Query()
	infoQuery.Set("access_token", accessToken)
	infoQuery.Set("code", code)
	infoURL.RawQuery = infoQuery.Encode()
	infoValues, err := getEndpointJSON(ctx, infoURL.String(), nil, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	if err := weChatError(infoValues); err != nil {
		return store.ExternalProfile{}, err
	}
	userID := firstString(infoValues, "userid", "UserId", "openid")
	if userID == "" {
		return store.ExternalProfile{}, errors.New("wecom userinfo response is missing userid")
	}
	profile := store.ExternalProfile{ExternalUserID: userID, Username: userID}

	// Member profile (name / email / mobile / avatar). Best-effort: an app
	// without contact read permission still gets a working login by userid.
	detailURL, detailErr := url.Parse(weComUserDetailDefault)
	if detailErr == nil {
		detailQuery := detailURL.Query()
		detailQuery.Set("access_token", accessToken)
		detailQuery.Set("userid", userID)
		detailURL.RawQuery = detailQuery.Encode()
		if detail, err := getEndpointJSON(ctx, detailURL.String(), nil, allowPrivate); err == nil && weChatError(detail) == nil {
			profile.Nickname = firstString(detail, "name", "alias")
			// Enterprise directory data is administered by the org's admins,
			// so it counts as verified for account matching.
			if email := firstString(detail, "email"); email != "" {
				profile.Email, profile.EmailVerified = email, true
			}
			if mobile := firstString(detail, "mobile"); mobile != "" {
				profile.Mobile, profile.MobileVerified = mobile, true
			}
			profile.Avatar = firstString(detail, "avatar", "thumb_avatar")
			profile.RawJSON = encodeRawProfile(map[string]any{"userinfo": infoValues, "detail": detail})
			return profile, nil
		}
	}
	profile.RawJSON = encodeRawProfile(infoValues)
	return profile, nil
}

func fetchDingTalkProfile(ctx context.Context, provider store.AuthProvider, secret, code string, allowPrivate bool) (store.ExternalProfile, error) {
	// DingTalk v2 token exchange is a JSON POST, not a form POST.
	tokenURL := endpointOr(provider.TokenURL, dingTalkTokenDefault)
	payload, err := json.Marshal(map[string]string{
		"clientId": provider.ClientID, "clientSecret": secret,
		"code": code, "grantType": "authorization_code",
	})
	if err != nil {
		return store.ExternalProfile{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(string(payload)))
	if err != nil {
		return store.ExternalProfile{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	tokenValues, err := decodeJSONResponse(ctx, oauthHTTPClient(allowPrivate), request)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	accessToken := firstString(tokenValues, "accessToken")
	if accessToken == "" {
		return store.ExternalProfile{}, errors.New("dingtalk token response is missing accessToken")
	}

	profileValues, err := getEndpointJSON(ctx, endpointOr(provider.UserInfoURL, dingTalkUserinfoDefault),
		map[string]string{"Authorization": "Bearer " + accessToken}, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	// unionId is stable across the org's apps; openId only identifies this one.
	raw := encodeRawProfile(profileValues)
	email := firstString(profileValues, "email")
	mobile := firstString(profileValues, "mobile")
	return store.ExternalProfile{
		ExternalUserID: firstString(profileValues, "unionId", "openId"),
		Username:       firstString(profileValues, "openId"),
		Nickname:       firstString(profileValues, "nick"),
		// Enterprise directory fields are admin-managed, so they count as verified.
		Email: email, EmailVerified: email != "",
		Mobile: mobile, MobileVerified: mobile != "",
		Avatar:  firstString(profileValues, "avatarUrl"),
		RawJSON: raw,
	}, nil
}

func fetchFeiShuProfile(ctx context.Context, provider store.AuthProvider, secret, code string, allowPrivate bool) (store.ExternalProfile, error) {
	// Feishu v2 token endpoint is a JSON POST.
	tokenURL := endpointOr(provider.TokenURL, feiShuTokenDefault)
	payload, err := json.Marshal(map[string]string{
		"grant_type": "authorization_code", "client_id": provider.ClientID,
		"client_secret": secret, "code": code, "redirect_uri": provider.CallbackURL,
	})
	if err != nil {
		return store.ExternalProfile{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(string(payload)))
	if err != nil {
		return store.ExternalProfile{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	tokenValues, err := decodeJSONResponse(ctx, oauthHTTPClient(allowPrivate), request)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	accessToken := firstString(tokenValues, "access_token")
	if accessToken == "" {
		return store.ExternalProfile{}, errors.New("feishu token response is missing access_token")
	}

	profileValues, err := getEndpointJSON(ctx, endpointOr(provider.UserInfoURL, feiShuUserinfoDefault),
		map[string]string{"Authorization": "Bearer " + accessToken, "Accept": "application/json"}, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	// The v1 userinfo envelope wraps the profile in data{}.
	raw := encodeRawProfile(profileValues)
	values := unwrapData(profileValues)
	avatar := firstString(values, "avatar_url")
	if avatar == "" {
		if nested, ok := values["avatar"].(map[string]any); ok {
			avatar = firstString(nested, "avatar_240", "avatar_96", "avatar_origin")
		}
	}
	email := firstString(values, "email")
	mobile := firstString(values, "mobile")
	return store.ExternalProfile{
		ExternalUserID: firstString(values, "union_id", "open_id", "user_id"),
		Username:       firstString(values, "open_id"),
		Nickname:       firstString(values, "name", "en_name"),
		// Enterprise directory fields are admin-managed, so they count as verified.
		Email: email, EmailVerified: email != "",
		Mobile: mobile, MobileVerified: mobile != "",
		Avatar:  avatar,
		RawJSON: raw,
	}, nil
}

type appleClientSecretConfig struct {
	TeamID     string `json:"teamId"`
	KeyID      string `json:"keyId"`
	PrivateKey string `json:"privateKey"`
}

// appleClientSecret builds the short-lived ES256 JWT Apple requires as
// client_secret. The stored secret is JSON: {teamId, keyId, privateKey(PEM)}.
func appleClientSecret(clientID, secret string) (string, error) {
	var cfg appleClientSecretConfig
	if err := json.Unmarshal([]byte(secret), &cfg); err != nil {
		return "", errors.New("apple client secret must be JSON with teamId, keyId and privateKey")
	}
	if strings.TrimSpace(cfg.TeamID) == "" || strings.TrimSpace(cfg.KeyID) == "" || strings.TrimSpace(cfg.PrivateKey) == "" {
		return "", errors.New("apple client secret is incomplete")
	}
	block, _ := pem.Decode([]byte(cfg.PrivateKey))
	if block == nil {
		return "", errors.New("apple private key is not PEM")
	}
	var signingKey *ecdsa.PrivateKey
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if ecKey, ok := parsed.(*ecdsa.PrivateKey); ok {
			signingKey = ecKey
		}
	}
	if signingKey == nil {
		if ecKey, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
			signingKey = ecKey
		}
	}
	if signingKey == nil {
		return "", errors.New("apple private key is not an EC key")
	}
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss": cfg.TeamID,
		"iat": now.Unix(),
		"exp": now.Add(5 * time.Minute).Unix(),
		"aud": appleIssuer,
		"sub": clientID,
	})
	token.Header["kid"] = cfg.KeyID
	return token.SignedString(signingKey)
}

func fetchAppleProfile(ctx context.Context, provider store.AuthProvider, secret, code, nonce, userHint string, allowPrivate bool) (store.ExternalProfile, error) {
	clientSecret, err := appleClientSecret(provider.ClientID, secret)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {provider.CallbackURL}, "client_id": {provider.ClientID},
		"client_secret": {clientSecret},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointOr(provider.TokenURL, appleTokenDefault), strings.NewReader(form.Encode()))
	if err != nil {
		return store.ExternalProfile{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	tokenValues, err := decodeJSONResponse(ctx, oauthHTTPClient(allowPrivate), request)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	idToken := firstString(tokenValues, "id_token")
	claims, err := verifyIDToken(ctx, idToken, appleIssuer, provider.ClientID, appleJWKSURL, nonce, allowPrivate)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	profile := profileFromClaims(claims)
	if profile.ExternalUserID == "" {
		return store.ExternalProfile{}, errors.New("apple id_token has no subject")
	}
	if profile.Username == "" {
		profile.Username = firstString(claims, "email", "sub")
	}
	// Apple only sends the user's name on the very first authorization, in
	// the `user` form field: {"name":{"firstName":"...","lastName":"..."}}.
	if strings.TrimSpace(userHint) != "" {
		var hint struct {
			Name struct {
				FirstName string `json:"firstName"`
				LastName  string `json:"lastName"`
			} `json:"name"`
		}
		if json.Unmarshal([]byte(userHint), &hint) == nil {
			name := strings.TrimSpace(strings.TrimSpace(hint.Name.FirstName) + " " + strings.TrimSpace(hint.Name.LastName))
			if name != "" {
				profile.Nickname = name
			}
		}
	}
	if rawClaims, err := json.Marshal(claims); err == nil {
		profile.RawJSON = encodeRawProfile(map[string]any{"id_token_claims": json.RawMessage(rawClaims)})
	}
	return profile, nil
}

func unwrapData(values map[string]any) map[string]any {
	return oauth.UnwrapData(values)
}

// encodeRawProfile keeps the vendor payload for sys_social_user.profile_json.
func encodeRawProfile(values map[string]any) string {
	return oauth.EncodeRawProfile(values)
}
