package kernel_test

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"dragz-admin/backend/internal/kernel"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/plugins/all"
)

var update = flag.Bool("update", false, "rewrite testdata/routes.golden")

// auditAttribution mirrors internal/httpapi/audit.go: explicit AuditPermission
// first, then Permission, then AnyOf[0].
func auditAttribution(route plugin.Route) string {
	if route.AuditPermission != "" {
		return route.AuditPermission
	}
	if route.Permission != "" {
		return route.Permission
	}
	if len(route.AnyOf) > 0 {
		return route.AnyOf[0]
	}
	return ""
}

// TestRoutesGolden locks the builtin (core) route table to the P0 baseline.
// Any change to METHOD, PATH, auth requirement or audit attribution must be
// reflected in testdata/routes.golden together with a review note.
//
// Business plugins assembled into a staging tree contribute additional routes
// (covered by the per-edition OpenAPI golden in dragzer/build), so the golden
// only pins routes owned by builtin plugins. In a clean system checkout that
// is the whole compiled route table.
func TestRoutesGolden(t *testing.T) {
	registry, err := kernel.Build(all.All())
	if err != nil {
		t.Fatalf("build registry: %v", err)
	}
	builtin := make(map[string]bool)
	for _, meta := range registry.Metas() {
		if meta.Builtin {
			builtin[meta.ID] = true
		}
	}

	var got []string
	for _, bound := range registry.Routes() {
		if !builtin[bound.PluginID] {
			continue
		}
		route := bound.Route
		auth := "-"
		switch {
		case route.Platform:
			auth = "platform"
		case route.Permission != "":
			auth = route.Permission
		case len(route.AnyOf) > 0:
			auth = route.AnyOf[0]
		}
		audit := "-"
		// GET/HEAD/OPTIONS are never audited (auditRoute no-ops), so the
		// attribution column stays "-" for them, matching the old index.
		if route.Method != "GET" && route.Method != "HEAD" && route.Method != "OPTIONS" {
			audit = auditAttribution(route)
			if audit == "" {
				audit = "-"
			}
		}
		scope := "protected"
		if route.Public {
			scope = "public"
		}
		got = append(got, fmt.Sprintf("%s|%s|%s|%s|%s",
			strings.ToUpper(route.Method), route.Path, auth, audit, scope))
	}

	want := readGolden(t, "testdata/routes.golden")
	if *update {
		content := strings.Join(got, "\n") + "\n"
		if err := os.WriteFile("testdata/routes.golden", []byte(content), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	if len(got) != len(want) {
		t.Fatalf("route count changed: got %d, golden %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("route #%d drifted:\n  golden: %s\n  got:    %s", i+1, want[i], got[i])
		}
	}
}

func readGolden(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}
