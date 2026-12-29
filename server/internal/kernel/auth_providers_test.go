package kernel_test

import (
	"strings"
	"testing"

	"dragz-admin/server/internal/kernel"
	"dragz-admin/server/internal/plugin"
	"dragz-admin/server/platform/oauth"
)

type authPlugin struct {
	meta  plugin.Meta
	specs []oauth.AuthProviderSpec
}

func (p authPlugin) Meta() plugin.Meta                       { return p.meta }
func (p authPlugin) Routes() []plugin.Route                  { return nil }
func (p authPlugin) AuthProviders() []oauth.AuthProviderSpec { return p.specs }

func TestBuildRejectsDuplicateAuthProviderType(t *testing.T) {
	_, err := kernel.Build([]plugin.Plugin{
		authPlugin{meta: plugin.Meta{ID: "alpha", Builtin: true}, specs: []oauth.AuthProviderSpec{
			{Type: "wechat_mini", UserType: oauth.UserTypeMember},
		}},
		authPlugin{meta: plugin.Meta{ID: "beta"}, specs: []oauth.AuthProviderSpec{
			{Type: "wechat_mini", UserType: oauth.UserTypeMember},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "wechat_mini") {
		t.Fatalf("expected duplicate provider type error, got %v", err)
	}
}

func TestBuildRejectsInvalidAuthProviderUserType(t *testing.T) {
	_, err := kernel.Build([]plugin.Plugin{
		authPlugin{meta: plugin.Meta{ID: "alpha", Builtin: true}, specs: []oauth.AuthProviderSpec{
			{Type: "wechat_mini", UserType: "user"},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "userType") {
		t.Fatalf("expected invalid userType error, got %v", err)
	}
}

func TestBuildRejectsSelfClaimedOwnerPlugin(t *testing.T) {
	_, err := kernel.Build([]plugin.Plugin{
		authPlugin{meta: plugin.Meta{ID: "alpha", Builtin: true}, specs: []oauth.AuthProviderSpec{
			{Type: "wechat_mini", UserType: oauth.UserTypeMember, OwnerPlugin: "beta"},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "owner plugin") {
		t.Fatalf("expected owner plugin mismatch error, got %v", err)
	}
}

func TestBuildStampsOwnerAndFiltersBySurfaceAndEnabled(t *testing.T) {
	registry, err := kernel.Build([]plugin.Plugin{
		authPlugin{meta: plugin.Meta{ID: "alpha", Builtin: true}, specs: []oauth.AuthProviderSpec{
			{Type: "github", UserType: oauth.UserTypeAdmin},
		}},
		authPlugin{meta: plugin.Meta{ID: "wxmini"}, specs: []oauth.AuthProviderSpec{
			{Type: "wechat_mini", UserType: oauth.UserTypeMember},
		}},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	spec, ok := registry.AuthProviders().ByType("wechat_mini")
	if !ok || spec.OwnerPlugin != "wxmini" {
		t.Fatalf("expected OwnerPlugin=wxmini, got %+v", spec)
	}
	enabled := map[string]bool{"alpha": true, "wxmini": true}
	isEnabled := func(id string) bool { return enabled[id] }

	admin := registry.AuthProviders().Enabled(oauth.UserTypeAdmin, isEnabled)
	if len(admin) != 1 || admin[0].Type != "github" {
		t.Fatalf("admin providers = %+v", admin)
	}
	member := registry.AuthProviders().Enabled(oauth.UserTypeMember, isEnabled)
	if len(member) != 1 || member[0].Type != "wechat_mini" {
		t.Fatalf("member providers = %+v", member)
	}
	enabled["wxmini"] = false
	if got := registry.AuthProviders().Enabled(oauth.UserTypeMember, isEnabled); len(got) != 0 {
		t.Fatalf("disabled wxmini should contribute no providers, got %+v", got)
	}
}

func TestBuildDualSurfaceProviderServesAdminAndMember(t *testing.T) {
	registry, err := kernel.Build([]plugin.Plugin{
		authPlugin{meta: plugin.Meta{ID: "alpha", Builtin: true}, specs: []oauth.AuthProviderSpec{
			{Type: "github", UserType: oauth.UserTypeBoth},
			{Type: "wecom", UserType: oauth.UserTypeAdmin},
		}},
		authPlugin{meta: plugin.Meta{ID: "wxmini"}, specs: []oauth.AuthProviderSpec{
			{Type: "wechat_mini", UserType: oauth.UserTypeMember},
		}},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	enabled := map[string]bool{"alpha": true, "wxmini": true}
	isEnabled := func(id string) bool { return enabled[id] }

	admin := registry.AuthProviders().Enabled(oauth.UserTypeAdmin, isEnabled)
	if len(admin) != 2 {
		t.Fatalf("admin providers = %+v, want github + wecom", admin)
	}
	member := registry.AuthProviders().Enabled(oauth.UserTypeMember, isEnabled)
	if len(member) != 2 || member[0].Type != "github" || member[1].Type != "wechat_mini" {
		t.Fatalf("member providers = %+v, want github + wechat_mini", member)
	}
	spec, _ := registry.AuthProviders().ByType("github")
	if !spec.Serves(oauth.UserTypeAdmin) || !spec.Serves(oauth.UserTypeMember) {
		t.Fatalf("dual-surface github should serve both surfaces: %+v", spec)
	}
	wecom, _ := registry.AuthProviders().ByType("wecom")
	if !wecom.Serves(oauth.UserTypeAdmin) || wecom.Serves(oauth.UserTypeMember) {
		t.Fatalf("admin-only wecom must not serve member: %+v", wecom)
	}
}
