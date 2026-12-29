package httpapi

import (
	"context"
	"testing"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/pluginstate"
	"dragz-admin/server/platform/oauth"
)

type fakePluginRuntime struct {
	pluginstate.Runtime
	enabled map[string]bool
}

func (f fakePluginRuntime) Enabled(pluginID string) bool { return f.enabled[pluginID] }

func TestAuthProviderCatalogRespectsPluginEnabledAndUserType(t *testing.T) {
	registry := oauth.NewRegistry([]oauth.AuthProviderSpec{
		{Type: "wechat_mini", UserType: oauth.UserTypeMember, OwnerPlugin: "wxmini", SingleInstance: true},
		{Type: "github", UserType: oauth.UserTypeAdmin, OwnerPlugin: "social", SingleInstance: true},
	})
	ctx := &app.Context{
		AuthProviders: registry,
		Plugins:       fakePluginRuntime{enabled: map[string]bool{"wxmini": true}},
	}
	rctx := context.Background()

	spec, ok := authProviderSpec(ctx, rctx, "wechat_mini")
	if !ok || spec.UserType != oauth.UserTypeMember || spec.OwnerPlugin != "wxmini" {
		t.Fatalf("expected enabled wxmini spec, got %+v (ok=%v)", spec, ok)
	}
	if isAdminAuthProvider(ctx, rctx, "wechat_mini") {
		t.Fatal("member-only wechat_mini must never be exposed on the admin login surface")
	}
	if _, ok := authProviderSpec(ctx, rctx, "github"); ok {
		t.Fatal("disabled social plugin must not contribute github")
	}
	if got := adminAuthProviderSpecs(ctx, rctx); len(got) != 0 {
		t.Fatalf("expected no admin providers, got %+v", got)
	}

	ctx.Plugins = fakePluginRuntime{enabled: map[string]bool{"wxmini": true, "social": true}}
	admin := adminAuthProviderSpecs(ctx, rctx)
	if len(admin) != 1 || admin[0].Type != "github" {
		t.Fatalf("admin providers = %+v", admin)
	}
}

func TestProviderSelectionParsingAndFiltering(t *testing.T) {
	selected := map[string]bool{}
	for _, value := range oauth.ParseProviderSelection(`["github", "wecom"]`) {
		selected[value] = true
	}
	if len(selected) != 2 || !selected["github"] || !selected["wecom"] {
		t.Fatalf("unexpected selection: %+v", selected)
	}
	if got := oauth.ParseProviderSelection("not-json"); len(got) != 0 {
		t.Fatalf("malformed selection must fail closed, got %+v", got)
	}
	specs := []oauth.AuthProviderSpec{
		{Type: "github", UserType: oauth.UserTypeAdmin},
		{Type: "google", UserType: oauth.UserTypeAdmin},
	}
	filtered := filterSelectedSpecs(specs, selected)
	if len(filtered) != 1 || filtered[0].Type != "github" {
		t.Fatalf("filtered specs = %+v", filtered)
	}
}

// The runtime interface remains satisfied by the fake above; this assertion
// keeps the compiler checking it even if Runtime grows new methods.
var _ pluginstate.Runtime = fakePluginRuntime{}

func TestDualSurfaceProviderExposedOnAdminAndMember(t *testing.T) {
	registry := oauth.NewRegistry([]oauth.AuthProviderSpec{
		{Type: "github", UserType: oauth.UserTypeBoth, OwnerPlugin: "social", SingleInstance: true},
		{Type: "wechat_mini", UserType: oauth.UserTypeMember, OwnerPlugin: "social", SingleInstance: true},
	})
	ctx := &app.Context{
		AuthProviders: registry,
		Plugins:       fakePluginRuntime{enabled: map[string]bool{"social": true}},
	}
	rctx := context.Background()

	if !isAdminAuthProvider(ctx, rctx, "github") {
		t.Fatal("dual-surface github must be exposed on the admin login surface")
	}
	if isAdminAuthProvider(ctx, rctx, "wechat_mini") {
		t.Fatal("member-only wechat_mini must never be exposed on the admin login surface")
	}
	admin := adminAuthProviderSpecs(ctx, rctx)
	if len(admin) != 1 || admin[0].Type != "github" {
		t.Fatalf("admin providers = %+v, want github only", admin)
	}
	member := registry.Enabled(oauth.UserTypeMember, func(string) bool { return true })
	if len(member) != 2 {
		t.Fatalf("member providers = %+v, want github + wechat_mini", member)
	}
}
