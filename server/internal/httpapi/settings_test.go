package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/store"
	"dragz-admin/server/platform/oauth"
)

func TestValidOAuthURL(t *testing.T) {
	tests := []struct {
		name         string
		value        string
		allowPrivate bool
		want         bool
	}{
		{name: "https", value: "https://accounts.example.com/oauth/token", want: true},
		{name: "https dev", value: "https://accounts.example.com/oauth/token", allowPrivate: true, want: true},
		{name: "plain http rejected in production", value: "http://accounts.example.com/oauth/token", want: false},
		{name: "local development", value: "http://127.0.0.1:5280/api/auth/oauth/1/callback", allowPrivate: true, want: true},
		{name: "private ip rejected in production", value: "https://10.0.0.8/token", want: false},
		{name: "loopback host rejected in production", value: "https://localhost/token", want: false},
		{name: "metadata ip rejected in production", value: "https://169.254.169.254/latest", want: false},
		{name: "missing scheme", value: "accounts.example.com/oauth", want: false},
		{name: "unsupported scheme", value: "file:///etc/passwd", want: false},
		{name: "credentials", value: "https://user:pass@example.com/token", want: false},
		{name: "fragment", value: "https://example.com/token#secret", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validOAuthURL(test.value, test.allowPrivate); got != test.want {
				t.Fatalf("validOAuthURL(%q, %v) = %v, want %v", test.value, test.allowPrivate, got, test.want)
			}
		})
	}
}

func TestConfigValueErrorKey(t *testing.T) {
	number := store.ConfigItem{ValueType: "number"}
	str := store.ConfigItem{ValueType: "string"}
	boolean := store.ConfigItem{ValueType: "boolean"}
	min, max := 1.0, 60.0
	pluginNumber := store.ConfigItem{ValueType: "number", Required: true, Min: &min, Max: &max, OwnerPlugin: "demo"}
	pluginString := store.ConfigItem{ValueType: "string", Required: true, OwnerPlugin: "demo"}
	tests := []struct {
		name     string
		metadata store.ConfigItem
		key      string
		value    string
		want     string
	}{
		{name: "number ok", metadata: number, key: "notice.revokeWindowMinutes", value: "30", want: ""},
		{name: "revoke unlimited", metadata: number, key: "notice.revokeWindowMinutes", value: "0", want: ""},
		{name: "revoke negative", metadata: number, key: "notice.revokeWindowMinutes", value: "-1", want: "errors.validation"},
		{name: "revoke too high", metadata: number, key: "notice.revokeWindowMinutes", value: "525601", want: "errors.validation"},
		{name: "number wrong type", metadata: number, key: "notice.revokeWindowMinutes", value: "abc", want: "errors.config_type_mismatch"},
		{name: "boolean ok", metadata: boolean, key: "x.enabled", value: "true", want: ""},
		{name: "string accepts anything", metadata: str, key: "system.companyName", value: "Acme", want: ""},
		{name: "password min length low", metadata: number, key: "security.password.minLength", value: "6", want: "errors.password_min_length_invalid"},
		{name: "password min length ok", metadata: number, key: "security.password.minLength", value: "12", want: ""},
		{name: "captcha type out of range", metadata: number, key: "security.captcha.type", value: "4", want: "errors.captcha_type_invalid"},
		{name: "captcha ttl low", metadata: number, key: "security.captcha.ttlMinutes", value: "0", want: "errors.validation"},
		{name: "captcha ttl high", metadata: number, key: "security.captcha.ttlMinutes", value: "61", want: "errors.validation"},
		{name: "captcha ttl ok", metadata: number, key: "security.captcha.ttlMinutes", value: "5", want: ""},
		{name: "invite ttl high", metadata: number, key: "security.inviteTtlHours", value: "721", want: "errors.validation"},
		{name: "invite ttl ok", metadata: number, key: "security.inviteTtlHours", value: "72", want: ""},
		{name: "plugin required number empty", metadata: pluginNumber, key: "demo.maxInvoices", value: "", want: "errors.validation"},
		{name: "plugin number below min", metadata: pluginNumber, key: "demo.maxInvoices", value: "0", want: "errors.validation"},
		{name: "plugin number above max", metadata: pluginNumber, key: "demo.maxInvoices", value: "61", want: "errors.validation"},
		{name: "plugin number ok", metadata: pluginNumber, key: "demo.maxInvoices", value: "30", want: ""},
		{name: "plugin required string empty", metadata: pluginString, key: "demo.label", value: " ", want: "errors.validation"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := configValueErrorKey(test.metadata, test.key, test.value); got != test.want {
				t.Fatalf("configValueErrorKey(%q, %q) = %q, want %q", test.key, test.value, got, test.want)
			}
		})
	}
}

func TestStorageBytesToLimitMb(t *testing.T) {
	const mib = 1 << 20
	tests := []struct {
		name  string
		bytes uint64
		want  int
	}{
		{name: "unset means no ceiling", bytes: 0, want: 0},
		{name: "whole MiB", bytes: 100 * mib, want: 100},
		{name: "rounds up so the hint never understates", bytes: 20*mib + 1, want: 21},
		{name: "one byte", bytes: 1, want: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := storageBytesToLimitMb(test.bytes); got != test.want {
				t.Fatalf("storageBytesToLimitMb(%d) = %d, want %d", test.bytes, got, test.want)
			}
		})
	}
}

func TestPickBilingual(t *testing.T) {
	label := store.BilingualText{ZH: "公告设置", EN: "Notices"}
	if got := pickBilingual(label, "zh"); got != "公告设置" {
		t.Fatalf("zh = %q", got)
	}
	if got := pickBilingual(label, "en"); got != "Notices" {
		t.Fatalf("en = %q", got)
	}
	if got := pickBilingual(store.BilingualText{ZH: "公告设置"}, "en"); got != "公告设置" {
		t.Fatalf("en fallback = %q", got)
	}
}

func TestAuthProviderInputUsesRequestedUserType(t *testing.T) {
	spec := oauth.AuthProviderSpec{Type: "github", UserType: oauth.UserTypeBoth, OwnerPlugin: "social"}
	input := authProviderInput(saveAuthProviderRequest{
		ProviderType: "github", ClientID: "cid", UserType: oauth.UserTypeMember,
	}, "cipher", spec)
	if input.ProviderType != "github" || input.ClientID != "cid" {
		t.Fatalf("expected trimmed provider/client, got %q/%q", input.ProviderType, input.ClientID)
	}
	if input.UserType != oauth.UserTypeMember || input.PluginID != "social" {
		t.Fatalf("expected requested userType + spec pluginID, got %q/%q", input.UserType, input.PluginID)
	}
}

func TestAllowedConfiguredUserType(t *testing.T) {
	tests := []struct {
		specUserType string
		requested    string
		want         bool
	}{
		{oauth.UserTypeBoth, oauth.UserTypeAdmin, true},
		{oauth.UserTypeBoth, oauth.UserTypeMember, true},
		{oauth.UserTypeBoth, oauth.UserTypeBoth, true},
		{oauth.UserTypeAdmin, oauth.UserTypeAdmin, true},
		{oauth.UserTypeAdmin, oauth.UserTypeMember, false},
		{oauth.UserTypeAdmin, oauth.UserTypeBoth, false},
		{oauth.UserTypeMember, oauth.UserTypeMember, true},
		{oauth.UserTypeMember, oauth.UserTypeAdmin, false},
		{oauth.UserTypeMember, oauth.UserTypeBoth, false},
		{oauth.UserTypeBoth, "user", false},
		{oauth.UserTypeBoth, "", false},
	}
	for _, test := range tests {
		spec := oauth.AuthProviderSpec{Type: "github", UserType: test.specUserType}
		if got := allowedConfiguredUserType(spec, test.requested); got != test.want {
			t.Errorf("allowedConfiguredUserType(%q, %q) = %v, want %v",
				test.specUserType, test.requested, got, test.want)
		}
	}
}

func TestValidateAuthProviderHonoursRequestedUserType(t *testing.T) {
	ctx := &app.Context{AuthProviders: oauth.NewRegistry([]oauth.AuthProviderSpec{
		{Type: "github", UserType: oauth.UserTypeBoth, OwnerPlugin: "social"},
		{Type: "wecom", UserType: oauth.UserTypeAdmin, OwnerPlugin: "social"},
		{Type: "wechat_mini", UserType: oauth.UserTypeMember, OwnerPlugin: "social"},
	})}
	tests := []struct {
		name         string
		providerType string
		requested    string
		wantOK       bool
		wantUserType string
	}{
		{"dual narrowed to admin", "github", oauth.UserTypeAdmin, true, oauth.UserTypeAdmin},
		{"dual narrowed to member", "github", oauth.UserTypeMember, true, oauth.UserTypeMember},
		{"dual both", "github", oauth.UserTypeBoth, true, oauth.UserTypeBoth},
		{"dual omitted falls back to spec", "github", "", true, oauth.UserTypeBoth},
		{"admin only", "wecom", oauth.UserTypeAdmin, true, oauth.UserTypeAdmin},
		{"admin cannot serve member", "wecom", oauth.UserTypeMember, false, ""},
		{"member only", "wechat_mini", oauth.UserTypeMember, true, oauth.UserTypeMember},
		{"member cannot serve admin", "wechat_mini", oauth.UserTypeAdmin, false, ""},
		{"invalid value", "github", "user", false, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/system/auth-providers", nil)
			req := saveAuthProviderRequest{
				ProviderType: test.providerType,
				ClientID:     "cid",
				ClientSecret: "secret",
				UserType:     test.requested,
			}
			_, ok := validateAuthProvider(w, r, ctx, &req)
			if ok != test.wantOK {
				t.Fatalf("validateAuthProvider ok = %v, want %v (body %s)", ok, test.wantOK, w.Body.String())
			}
			if ok && req.UserType != test.wantUserType {
				t.Fatalf("normalized userType = %q, want %q", req.UserType, test.wantUserType)
			}
		})
	}
}
