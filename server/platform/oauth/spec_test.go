package oauth

import "testing"

func TestSpecServesSurface(t *testing.T) {
	cases := []struct {
		userType string
		admin    bool
		member   bool
	}{
		{UserTypeAdmin, true, false},
		{UserTypeMember, false, true},
		{UserTypeBoth, true, true},
	}
	for _, tc := range cases {
		spec := AuthProviderSpec{Type: "github", UserType: tc.userType}
		if got := spec.Serves(UserTypeAdmin); got != tc.admin {
			t.Errorf("userType %q Serves(admin) = %v, want %v", tc.userType, got, tc.admin)
		}
		if got := spec.Serves(UserTypeMember); got != tc.member {
			t.Errorf("userType %q Serves(member) = %v, want %v", tc.userType, got, tc.member)
		}
	}
}

func TestRegistryEnabledIncludesDualSurface(t *testing.T) {
	registry := NewRegistry([]AuthProviderSpec{
		{Type: "github", UserType: UserTypeBoth, OwnerPlugin: "social"},
		{Type: "wecom", UserType: UserTypeAdmin, OwnerPlugin: "social"},
		{Type: "wechat_mini", UserType: UserTypeMember, OwnerPlugin: "social"},
	})
	enabled := func(string) bool { return true }
	if got := registry.Enabled(UserTypeAdmin, enabled); len(got) != 2 || got[0].Type != "github" || got[1].Type != "wecom" {
		t.Fatalf("admin providers = %+v", got)
	}
	if got := registry.Enabled(UserTypeMember, enabled); len(got) != 2 || got[0].Type != "github" || got[1].Type != "wechat_mini" {
		t.Fatalf("member providers = %+v", got)
	}
}

func TestParseProviderSelection(t *testing.T) {
	if got := ParseProviderSelection(`[" github ", "wechat", "github", ""]`); len(got) != 2 || got[0] != "github" || got[1] != "wechat" {
		t.Fatalf("selection = %v, want [github wechat]", got)
	}
	if got := ParseProviderSelection("not-json"); len(got) != 0 {
		t.Fatalf("malformed selection must fail closed, got %v", got)
	}
}

func TestValidateSpecAcceptsDualSurface(t *testing.T) {
	if err := ValidateSpec(AuthProviderSpec{Type: "github", UserType: UserTypeBoth}, "social"); err != nil {
		t.Fatalf("UserTypeBoth must be accepted: %v", err)
	}
	if err := ValidateSpec(AuthProviderSpec{Type: "github", UserType: "user"}, "social"); err == nil {
		t.Fatal("unknown userType must be rejected")
	}
}
