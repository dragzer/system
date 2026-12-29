package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/platform/oauth"
)

// authProviderCatalogItem is the single source of truth for the admin social
// configuration form. Only providers contributed by an enabled plugin appear.
type authProviderCatalogItem struct {
	ProviderType   string          `json:"providerType"`
	UserType       string          `json:"userType"`
	LabelKey       string          `json:"labelKey"`
	IconKey        string          `json:"iconKey"`
	SingleInstance bool            `json:"singleInstance"`
	Defaults       oauth.Endpoints `json:"defaults"`
	Fields         []string        `json:"fields"`
	Configured     bool            `json:"configured"`
	Enabled        bool            `json:"enabled"`
	OwnerPlugin    string          `json:"ownerPlugin"`
}

// authProviderRegistry resolves the kernel-built registry, falling back to the
// legacy core whitelist only in unit tests that construct app.Context directly.
func authProviderRegistry(ctx *app.Context) *oauth.Registry {
	if ctx != nil && ctx.AuthProviders != nil {
		return ctx.AuthProviders
	}
	return legacyAuthProviderRegistry()
}

func legacyAuthProviderRegistry() *oauth.Registry {
	specs := make([]oauth.AuthProviderSpec, 0, len(authProviderTypes)+len(dualProviderTypes)+len(memberProviderTypes))
	for providerType := range dualProviderTypes {
		defaults, _ := oauth.DefaultEndpointsFor(providerType)
		specs = append(specs, oauth.AuthProviderSpec{
			Type: providerType, UserType: oauth.UserTypeBoth,
			LabelKey: labelKeyFor(providerType), IconKey: providerType,
			SingleInstance: true, Defaults: defaults,
		})
	}
	for providerType := range authProviderTypes {
		defaults, _ := oauth.DefaultEndpointsFor(providerType)
		specs = append(specs, oauth.AuthProviderSpec{
			Type: providerType, UserType: oauth.UserTypeAdmin,
			LabelKey: labelKeyFor(providerType), IconKey: providerType,
			SingleInstance: true, Defaults: defaults,
		})
	}
	for providerType := range memberProviderTypes {
		specs = append(specs, oauth.AuthProviderSpec{
			Type: providerType, UserType: oauth.UserTypeMember,
			LabelKey: labelKeyFor(providerType), IconKey: providerType,
			SingleInstance: true,
		})
	}
	return oauth.NewRegistry(specs)
}

func labelKeyFor(providerType string) string {
	switch providerType {
	case "apple":
		return "system.settings.authProvider.typeApple"
	case "dingtalk":
		return "system.settings.authProvider.typeDingtalk"
	case "feishu":
		return "system.settings.authProvider.typeFeishu"
	case "github":
		return "system.settings.authProvider.typeGithub"
	case "gitlab":
		return "system.settings.authProvider.typeGitlab"
	case "google":
		return "system.settings.authProvider.typeGoogle"
	case "wechat":
		return "system.settings.authProvider.typeWechat"
	case "wecom":
		return "system.settings.authProvider.typeWecom"
	case "wechat_mini":
		return "system.settings.authProvider.typeWechatMini"
	case "wechat_mp":
		return "system.settings.authProvider.typeWechatMp"
	case "douyin":
		return "system.settings.authProvider.typeDouyin"
	default:
		return ""
	}
}

func pluginEnabledFn(ctx *app.Context) func(string) bool {
	if ctx == nil || ctx.Plugins == nil {
		return nil
	}
	return ctx.Plugins.Enabled
}

// selectedProviderTypes reads the install-time provider selections for every
// plugin that declares a ProviderSelectionKey. A nil result means no plugin
// uses selection (unit tests / legacy registry); a non-nil map is authoritative
// and fails closed when the config is missing or malformed.
func selectedProviderTypes(rctx context.Context, ctx *app.Context) map[string]bool {
	registry := authProviderRegistry(ctx)
	keys := make(map[string]bool)
	for _, spec := range registry.All() {
		if key := registry.SelectionKey(spec.OwnerPlugin); key != "" {
			keys[key] = true
		}
	}
	if len(keys) == 0 || ctx == nil || ctx.Auth == nil {
		return nil
	}
	selected := make(map[string]bool)
	for key := range keys {
		raw, err := ctx.Auth.ConfigValue(rctx, key)
		if err != nil {
			continue
		}
		for providerType := range parseProviderSelection(raw) {
			selected[providerType] = true
		}
	}
	return selected
}

// parseProviderSelection decodes the JSON array stored by the install dialog.
func parseProviderSelection(raw string) map[string]bool {
	selected := make(map[string]bool)
	var types []string
	if json.Unmarshal([]byte(raw), &types) != nil {
		return selected
	}
	for _, value := range types {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			selected[trimmed] = true
		}
	}
	return selected
}

// authProviderSpec resolves a provider from the compiled registry and enforces
// that its owning plugin is enabled and the type was selected at install time.
// A member-only type never serves the admin surface; a dual-surface type
// (UserTypeBoth) serves both admin and member.
func authProviderSpec(ctx *app.Context, rctx context.Context, providerType string) (oauth.AuthProviderSpec, bool) {
	spec, ok := authProviderRegistry(ctx).ByType(providerType)
	if !ok {
		return oauth.AuthProviderSpec{}, false
	}
	if isEnabled := pluginEnabledFn(ctx); isEnabled != nil && !isEnabled(spec.OwnerPlugin) {
		return oauth.AuthProviderSpec{}, false
	}
	if allowed := selectedProviderTypes(rctx, ctx); allowed != nil && !allowed[spec.Type] {
		return oauth.AuthProviderSpec{}, false
	}
	return spec, true
}

// authProviderCatalogHandler exposes the enabled and selected provider set for
// config UI and backend validation alike.
func authProviderCatalogHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListAuthProviders(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_list_failed")
			return
		}
		state := make(map[string]bool, len(items))
		for _, item := range items {
			state[item.ProviderType] = item.Enabled
		}
		allowed := selectedProviderTypes(r.Context(), ctx)
		catalog := make([]authProviderCatalogItem, 0)
		for _, spec := range authProviderRegistry(ctx).All() {
			if isEnabled := pluginEnabledFn(ctx); isEnabled != nil && !isEnabled(spec.OwnerPlugin) {
				continue
			}
			if allowed != nil && !allowed[spec.Type] {
				continue
			}
			enabled, configured := state[spec.Type]
			catalog = append(catalog, authProviderCatalogItem{
				ProviderType:   spec.Type,
				UserType:       spec.UserType,
				LabelKey:       spec.LabelKey,
				IconKey:        spec.IconKey,
				SingleInstance: spec.SingleInstance,
				Defaults:       spec.Defaults,
				Fields:         append([]string(nil), spec.ExtraFields...),
				Configured:     configured,
				Enabled:        enabled,
				OwnerPlugin:    spec.OwnerPlugin,
			})
		}
		ok(w, r, catalog)
	}
}

// adminAuthProviderSpecs returns the enabled and selected providers for the
// admin login surface (sys_user). Member-only types are excluded by UserType.
func adminAuthProviderSpecs(ctx *app.Context, rctx context.Context) []oauth.AuthProviderSpec {
	allowed := selectedProviderTypes(rctx, ctx)
	items := authProviderRegistry(ctx).Enabled(oauth.UserTypeAdmin, pluginEnabledFn(ctx))
	if allowed == nil {
		return items
	}
	return filterSelectedSpecs(items, allowed)
}

func filterSelectedSpecs(specs []oauth.AuthProviderSpec, allowed map[string]bool) []oauth.AuthProviderSpec {
	filtered := make([]oauth.AuthProviderSpec, 0, len(specs))
	for _, spec := range specs {
		if allowed[spec.Type] {
			filtered = append(filtered, spec)
		}
	}
	return filtered
}

func isAdminAuthProvider(ctx *app.Context, rctx context.Context, providerType string) bool {
	spec, ok := authProviderSpec(ctx, rctx, providerType)
	return ok && spec.Serves(oauth.UserTypeAdmin)
}
