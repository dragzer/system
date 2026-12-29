// Package oauth holds the shared OAuth2/OIDC contract used by the kernel,
// the core login flow and provider plugins.
//
// Plugins contribute AuthProviderSpec values through plugin.AuthProviderContributor.
// The kernel owns registration, uniqueness and owner attribution; the core owns
// state encryption, CSRF checks, binding and session issuance. Security
// primitives live here so plugins never implement them themselves.
package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"dragz-admin/server/internal/store"
)

// The two account surfaces a social provider can serve, plus the dual-surface
// marker for vendors that legitimately sign in both administrators and members.
// A provider type is admin-only, member-only or both: wechat_mini stays
// member-only and must never appear on the admin login page or be configured
// for sys_user.
const (
	UserTypeAdmin  = "admin"
	UserTypeMember = "member"
	// UserTypeBoth marks a provider usable on both surfaces (e.g. GitHub or
	// WeChat). Bindings in sys_social_user still record the concrete surface
	// they were created on.
	UserTypeBoth = "both"
)

// Endpoints holds the vendor defaults applied when an operator leaves the
// corresponding field in sys_social_provider empty.
type Endpoints struct {
	AuthorizeURL string `json:"authorizeUrl"`
	TokenURL     string `json:"tokenUrl"`
	UserInfoURL  string `json:"userInfoUrl"`
	Scopes       string `json:"scopes"`
}

// ProfileFetchParams carries everything a provider adapter needs to exchange
// an authorization code and normalise the remote profile.
type ProfileFetchParams struct {
	Provider     store.AuthProvider
	Secret       string
	Code         string
	Verifier     string
	Nonce        string
	UserHint     string
	AllowPrivate bool
}

// AuthProviderSpec is the complete description of one provider type. UserType
// declares the maximum account surfaces the vendor can serve: admin, member or
// both. The admin form lets the operator narrow a dual-surface vendor to one
// surface; the stored user_type is validated against this capability, never
// broader than it. A dual-surface vendor stays one row shared by both surfaces.
type AuthProviderSpec struct {
	// Type is the stable provider_type stored in sys_social_provider.
	Type string
	// UserType is UserTypeAdmin, UserTypeMember or UserTypeBoth.
	UserType string
	// LabelKey resolves in both server and admin locale catalogues.
	LabelKey string
	// IconKey identifies the login button / list icon.
	IconKey string
	// SingleInstance requests the "at most one row" UX on the config page.
	SingleInstance bool
	// Defaults are the vendor endpoints shown as form placeholders and used
	// by the runtime when the saved row leaves them blank.
	Defaults Endpoints
	// ExtraFields lists provider-specific required fields beyond the common
	// form (e.g. "agentId" for WeCom).
	ExtraFields []string
	// OwnerPlugin is filled by the kernel from Meta().ID; plugins cannot set it.
	OwnerPlugin string
	// CallbackFormPost is true only for Apple's response_mode=form_post.
	CallbackFormPost bool
	// Authorize renders the provider-specific redirect URL.
	Authorize func(provider store.AuthProvider, state, challenge, nonce string) (string, error)
	// FetchProfile exchanges the code and returns a normalised profile.
	FetchProfile func(ctx context.Context, params ProfileFetchParams) (store.ExternalProfile, error)
	// Validate checks provider-specific credential shape (e.g. Apple's ES256
	// JSON secret) before anything is written to the database.
	Validate func(clientID, secret string) error
}

// Serves reports whether the provider is usable on the given account surface.
// A dual-surface provider (UserTypeBoth) serves both admin and member; a
// single-surface provider serves only its own surface.
func (s AuthProviderSpec) Serves(userType string) bool {
	return s.UserType == userType || s.UserType == UserTypeBoth
}

// Registry is the validated, process-wide set of compiled providers.
type Registry struct {
	byType        map[string]AuthProviderSpec
	order         []AuthProviderSpec
	selectionKeys map[string]string
}

// NewRegistry builds an immutable lookup from kernel-validated specs. An
// optional map records the sys_config key holding enable-time provider
// selections for each owning plugin.
func NewRegistry(specs []AuthProviderSpec, selectionKeys ...map[string]string) *Registry {
	r := &Registry{
		byType:        make(map[string]AuthProviderSpec, len(specs)),
		order:         append([]AuthProviderSpec(nil), specs...),
		selectionKeys: make(map[string]string),
	}
	for _, keys := range selectionKeys {
		for pluginID, key := range keys {
			r.selectionKeys[pluginID] = key
		}
	}
	for _, spec := range specs {
		r.byType[spec.Type] = spec
	}
	return r
}

// SelectionKey returns the sys_config key holding enable-time selections for
// one plugin, or "" when the plugin has no provider choices.
func (r *Registry) SelectionKey(pluginID string) string {
	if r == nil {
		return ""
	}
	return r.selectionKeys[pluginID]
}

// PluginTypes lists every provider type contributed by one plugin, regardless
// of the current install selection.
func (r *Registry) PluginTypes(pluginID string) []string {
	if r == nil {
		return nil
	}
	types := make([]string, 0)
	for _, spec := range r.order {
		if spec.OwnerPlugin == pluginID {
			types = append(types, spec.Type)
		}
	}
	return types
}

// ByType resolves one provider type.
func (r *Registry) ByType(providerType string) (AuthProviderSpec, bool) {
	if r == nil {
		return AuthProviderSpec{}, false
	}
	spec, ok := r.byType[strings.TrimSpace(providerType)]
	return spec, ok
}

// Enabled returns the providers available for one account surface, filtered by
// the owning plugin's runtime state. A nil isEnabled treats everything as
// enabled (mirrors app.Context.Plugins == nil in tests).
func (r *Registry) Enabled(userType string, isEnabled func(string) bool) []AuthProviderSpec {
	if r == nil {
		return nil
	}
	items := make([]AuthProviderSpec, 0, len(r.order))
	for _, spec := range r.order {
		if !spec.Serves(userType) {
			continue
		}
		if isEnabled != nil && !isEnabled(spec.OwnerPlugin) {
			continue
		}
		items = append(items, spec)
	}
	return items
}

// All returns every registered provider regardless of plugin state.
func (r *Registry) All() []AuthProviderSpec {
	if r == nil {
		return nil
	}
	return append([]AuthProviderSpec(nil), r.order...)
}

// ParseProviderSelection decodes the JSON array of provider types stored under
// a plugin's ProviderSelectionKey. Malformed values fail closed to an empty
// list so no unselected vendor is ever exposed.
func ParseProviderSelection(raw string) []string {
	var types []string
	if json.Unmarshal([]byte(raw), &types) != nil {
		return nil
	}
	seen := make(map[string]bool, len(types))
	selected := make([]string, 0, len(types))
	for _, value := range types {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		selected = append(selected, trimmed)
	}
	return selected
}

// ValidateSpec enforces the invariants the kernel relies on at startup.
func ValidateSpec(spec AuthProviderSpec, pluginID string) error {
	if strings.TrimSpace(spec.Type) == "" {
		return fmt.Errorf("plugin %q: auth provider type is empty", pluginID)
	}
	switch spec.UserType {
	case UserTypeAdmin, UserTypeMember, UserTypeBoth:
	default:
		return fmt.Errorf("plugin %q: auth provider %q has invalid userType %q", pluginID, spec.Type, spec.UserType)
	}
	if spec.OwnerPlugin != "" && spec.OwnerPlugin != pluginID {
		return fmt.Errorf("plugin %q: auth provider %q cannot claim owner plugin %q", pluginID, spec.Type, spec.OwnerPlugin)
	}
	return nil
}
