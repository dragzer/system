package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ValidOAuthURL accepts absolute HTTP(S) URLs without credentials or fragment.
// Production (allowPrivate=false) requires HTTPS and rejects loopback/private
// literals; local development may use http://localhost / 127.0.0.1.
func ValidOAuthURL(value string, allowPrivate bool) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return false
	}
	switch parsed.Scheme {
	case "https":
	case "http":
		if !allowPrivate {
			return false
		}
	default:
		return false
	}
	if !allowPrivate && IsPrivateHost(host) {
		return false
	}
	return true
}

// IsPrivateHost reports whether host resolves to a non-public literal or
// private suffix.
func IsPrivateHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return !IsPublicIP(ip)
	}
	return false
}

// IsPublicIP mirrors the file-fetch SSRF policy: loopback, RFC1918, link-local,
// multicast, unspecified and CGNAT addresses are all internal.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return false
	}
	return true
}

// HTTPClient returns the outbound client for token/userinfo/discovery calls.
// Unless allowPrivate is set, the dialer resolves the host once and refuses
// non-public addresses, so an operator-supplied URL cannot be pointed at
// loopback, RFC1918 or cloud metadata endpoints.
func HTTPClient(allowPrivate bool) *http.Client {
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 10 * time.Second,
	}
	if !allowPrivate {
		base := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("oauth endpoint has no address")
			}
			for _, ip := range ips {
				if !IsPublicIP(ip.IP) {
					return nil, errors.New("oauth endpoint resolves to a non-public address")
				}
			}
			var lastErr error
			for _, ip := range ips {
				conn, err := base.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		}
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: transport}
}

// PKCEChallenge computes the S256 code challenge for a PKCE verifier.
func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// SafeReturnPath keeps redirect targets on this origin.
func SafeReturnPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return "/auth/oauth-callback"
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.IsAbs() || parsed.Host != "" {
		return "/auth/oauth-callback"
	}
	return value
}

// AddQueryValue sets one query parameter on a relative callback path.
func AddQueryValue(rawURL, key, value string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "/auth/oauth-callback?code=" + url.QueryEscape(value)
	}
	query := parsed.Query()
	query.Set(key, value)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// EndpointOr returns the configured value when non-blank, else the fallback.
func EndpointOr(configured, fallback string) string {
	trimmed := strings.TrimSpace(configured)
	if trimmed != "" {
		return trimmed
	}
	return fallback
}

// DecodeJSONResponse executes request and decodes a JSON object response.
func DecodeJSONResponse(ctx context.Context, client *http.Client, request *http.Request) (map[string]any, error) {
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New("oauth endpoint rejected request")
	}
	var values map[string]any
	if json.Unmarshal(body, &values) != nil {
		return nil, errors.New("oauth endpoint response is not JSON")
	}
	return values, nil
}

// GetEndpointJSON issues an authenticated GET and decodes the JSON envelope.
func GetEndpointJSON(ctx context.Context, target string, headers map[string]string, allowPrivate bool) (map[string]any, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	return DecodeJSONResponse(ctx, HTTPClient(allowPrivate), request)
}

// ProbeEndpoint issues an unauthenticated GET and treats any HTTP status below
// 500 as reachable: token endpoints routinely answer 400/401/405 to a bare GET.
func ProbeEndpoint(ctx context.Context, target string, allowPrivate bool) (bool, string) {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target, nil)
	if err != nil {
		return false, err.Error()
	}
	request.Header.Set("Accept", "application/json")
	response, err := HTTPClient(allowPrivate).Do(request)
	if err != nil {
		return false, err.Error()
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 {
		return false, fmt.Sprintf("HTTP %d", response.StatusCode)
	}
	return true, fmt.Sprintf("HTTP %d", response.StatusCode)
}

// FirstString returns the first non-blank string (or numeric id) among keys.
func FirstString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, exists := values[key]; exists && value != nil {
			switch typed := value.(type) {
			case string:
				if strings.TrimSpace(typed) != "" {
					return strings.TrimSpace(typed)
				}
			case float64:
				return strconv.FormatInt(int64(typed), 10)
			}
		}
	}
	return ""
}

// UnwrapData lifts the data{} envelope used by Feishu v1.
func UnwrapData(values map[string]any) map[string]any {
	if nested, ok := values["data"].(map[string]any); ok {
		return nested
	}
	return values
}

// WeChatError reports the errcode/errmsg envelope used by 微信/企业微信.
func WeChatError(values map[string]any) error {
	if code, exists := values["errcode"]; exists {
		if numeric, ok := code.(float64); ok && numeric != 0 {
			return errors.New("wechat endpoint returned an error code")
		}
	}
	return nil
}

// EncodeRawProfile keeps the vendor payload for sys_social_user.profile_json,
// capped at 32 KiB.
func EncodeRawProfile(values map[string]any) string {
	payload, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	raw := string(payload)
	if len(raw) > 32*1024 {
		raw = raw[:32*1024]
	}
	return raw
}
