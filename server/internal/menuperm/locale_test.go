package menuperm_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"dragz-admin/server/internal/kernel"
	"dragz-admin/server/internal/menuperm"
	"dragz-admin/server/plugins/all"
)

// TestLocaleCoverage pins the contract between the compiled-in menu/route
// catalog and the frontend English locale pack.
//
// Every seeded menu and every declared permission button gets a sys_menu row
// at startup, and the UI falls back to the stored Chinese name when its locale
// key is missing — so the omission is invisible in Chinese-only testing. This
// test fails CI instead, forcing menu.<code> / perm.<code> to land in
// admin/src/locales/en.json in the same change as the menu or route.
func TestLocaleCoverage(t *testing.T) {
	registry, err := kernel.Build(all.All())
	if err != nil {
		t.Fatalf("build registry: %v", err)
	}

	menuIDs := make(map[string]uint64, len(seedMenuIDs)+32)
	for code, id := range seedMenuIDs {
		menuIDs[code] = id
	}
	builtin := make(map[string]bool)
	nextID := uint64(500)
	for _, meta := range registry.Metas() {
		builtin[meta.ID] = meta.Builtin
		for _, menu := range meta.Menus {
			if menu.Code == "" {
				continue
			}
			menuIDs[menu.Code] = nextID
			nextID++
		}
	}

	routes := make([]menuperm.Route, 0, len(registry.Routes()))
	for _, bound := range registry.Routes() {
		codes := make([]string, 0, len(bound.Route.AnyOf)+1)
		if bound.Route.Permission != "" {
			codes = append(codes, bound.Route.Permission)
		}
		codes = append(codes, bound.Route.AnyOf...)
		routes = append(routes, menuperm.Route{
			PluginID: bound.PluginID,
			Codes:    codes,
			MenuCode: bound.Route.MenuCode,
			Method:   bound.Route.Method,
			Path:     bound.Route.Path,
			Builtin:  builtin[bound.PluginID],
		})
	}
	buttons, unresolved := menuperm.Build(routes, menuIDs)
	for _, item := range unresolved {
		if item.Builtin {
			t.Errorf("core permission %q (plugin %q) resolves to no menu page", item.Code, item.PluginID)
		}
	}

	packPath := filepath.Join("..", "..", "..", "admin", "src", "locales", "en.json")
	raw, err := os.ReadFile(packPath)
	if err != nil {
		t.Fatalf("read %s: %v", packPath, err)
	}
	var pack struct {
		Menu map[string]any `json:"menu"`
		Perm map[string]any `json:"perm"`
	}
	if err := json.Unmarshal(raw, &pack); err != nil {
		t.Fatalf("parse %s: %v", packPath, err)
	}
	check := func(namespace, key string) {
		t.Helper()
		var section map[string]any
		switch namespace {
		case "menu":
			section = pack.Menu
		case "perm":
			section = pack.Perm
		}
		value, ok := section[key]
		if !ok {
			t.Errorf("%s is missing %s.%s; add the English label in the same change as the menu or route", packPath, namespace, key)
			return
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			t.Errorf("%s.%s must be a non-empty English string", namespace, key)
			return
		}
		if strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("%s.%s still contains Chinese text %q", namespace, key, text)
		}
	}

	for code := range menuIDs {
		check("menu", code)
	}
	for _, button := range buttons {
		check("menu", button.ParentKey)
		check("perm", button.Code)
	}
}
