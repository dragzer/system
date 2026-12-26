package pluginapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackAssembleFlatPageRoundTrip(t *testing.T) {
	repo := t.TempDir()
	backend := filepath.Join(repo, "backend")
	pluginDir := filepath.Join(backend, "plugins", "demo")
	mustMkdir(t, pluginDir)
	mustMkdir(t, filepath.Join(backend, "plugins", "all"))
	mustMkdir(t, filepath.Join(backend, "plugins", "system"))
	mustWrite(t, filepath.Join(backend, "plugins", "system", "plugin.go"), "package system\n")
	mustWrite(t, filepath.Join(backend, "plugins", "all", "all.go"), `package all

import (
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/plugins/system"
)

func All() []plugin.Plugin {
	return []plugin.Plugin{
		system.Plugin{},
		// scaffold:insert
	}
}
`)
	mustWrite(t, filepath.Join(pluginDir, "plugin.go"), "package demo\n")
	mustWrite(t, filepath.Join(pluginDir, ManifestFileName), `{
  "id": "demo",
  "name": "Demo",
  "version": "0.1.0",
  "dependsOn": ["system"],
  "engineRange": ">=1.0.0 <2.0.0",
  "components": ["/demo/list"]
}
`)

	// Flat page layout: a single .tsx module instead of a page directory.
	pageFile := filepath.Join(repo, "frontend", "admin", "src", "pages", "demo", "list.tsx")
	mustWrite(t, pageFile, "export function DemoListPage() { return null }\n")
	mustWrite(t, filepath.Join(repo, "frontend", "admin", "src", "pages", "demo", "list.test.tsx"), "// flat page test\n")

	routerDir := filepath.Join(repo, "frontend", "admin", "src", "router")
	mustMkdir(t, routerDir)
	mustWrite(t, filepath.Join(routerDir, "page-map.tsx"), `export const pageMap = {
  '/demo/list': named(() => import('@/pages/demo/list'), 'DemoListPage'),
  '/profile/index': null,
};
`)
	mustWrite(t, filepath.Join(routerDir, "page-map.test.tsx"), `const backendComponents=[
  '/profile/index',
];
`)

	locDir := filepath.Join(repo, "frontend", "admin", "src", "locales")
	mustMkdir(t, locDir)
	mustWrite(t, filepath.Join(locDir, "en.json"), `{
  "pages": {
    "demo_list": {
      "title": "Demo list"
    },
    "demo_level": {
      "title": "Demo level"
    },
    "other": {
      "title": "Other"
    }
  }
}
`)
	mustWrite(t, filepath.Join(locDir, "zh.json"), `{
  "pages": {
    "demo_list": {
      "title": "演示列表"
    },
    "demo_level": {
      "title": "演示等级"
    },
    "other": {
      "title": "其他"
    }
  }
}
`)

	host := HostPaths{RepoRoot: repo, BackendRoot: backend}
	repoLayout := filepath.Join(t.TempDir(), "repo-demo")
	out, err := Pack(PackOptions{Host: host, PluginID: "demo", OutputDir: repoLayout})
	if err != nil {
		t.Fatalf("pack: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, FrontendPagesDir, "demo", "list.tsx")); err != nil {
		t.Fatalf("flat page not packed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, FrontendPagesDir, "demo", "list.test.tsx")); err != nil {
		t.Fatalf("flat page test not packed: %v", err)
	}
	frag, err := os.ReadFile(filepath.Join(out, FrontendLocalesDir, "en.json"))
	if err != nil {
		t.Fatalf("locale fragment: %v", err)
	}
	if !strings.Contains(string(frag), `"demo_list"`) || !strings.Contains(string(frag), `"demo_level"`) {
		t.Fatalf("prefixed locale keys not extracted: %s", frag)
	}
	if strings.Contains(string(frag), `"other"`) {
		t.Fatalf("foreign locale key extracted: %s", frag)
	}

	// Clean host without the plugin's flat page or locale keys.
	repo2 := t.TempDir()
	backend2 := filepath.Join(repo2, "backend")
	mustMkdir(t, filepath.Join(backend2, "plugins", "all"))
	mustMkdir(t, filepath.Join(backend2, "plugins", "system"))
	mustWrite(t, filepath.Join(backend2, "plugins", "system", "plugin.go"), "package system\n")
	mustWrite(t, filepath.Join(backend2, "plugins", "all", "all.go"), `package all

import (
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/plugins/system"
)

func All() []plugin.Plugin {
	return []plugin.Plugin{
		system.Plugin{},
		// scaffold:insert
	}
}
`)
	mustMkdir(t, filepath.Join(repo2, "frontend", "admin", "src", "pages"))
	mustMkdir(t, filepath.Join(repo2, "frontend", "admin", "src", "router"))
	mustWrite(t, filepath.Join(repo2, "frontend", "admin", "src", "router", "page-map.tsx"), `export const pageMap = {
  '/profile/index': null,
};
`)
	mustWrite(t, filepath.Join(repo2, "frontend", "admin", "src", "router", "page-map.test.tsx"), `const backendComponents=[
  '/profile/index',
];
`)
	mustMkdir(t, filepath.Join(repo2, "frontend", "admin", "src", "locales"))
	mustWrite(t, filepath.Join(repo2, "frontend", "admin", "src", "locales", "en.json"), `{
  "pages": {
    "legacy": {
      "title": "Legacy"
    },
    "demo_level": {
      "title": "Old level"
    }
  }
}
`)
	mustWrite(t, filepath.Join(repo2, "frontend", "admin", "src", "locales", "zh.json"), `{
  "pages": {
    "legacy": {
      "title": "遗留"
    }
  }
}
`)

	zipPath := filepath.Join(t.TempDir(), "plugin-demo-v0.1.0.zip")
	if _, err := Pack(PackOptions{Host: host, PluginID: "demo", OutputZip: zipPath}); err != nil {
		t.Fatalf("pack zip: %v", err)
	}
	res, err := Assemble(AssembleOptions{
		Host:    HostPaths{RepoRoot: repo2, BackendRoot: backend2},
		ZipPath: zipPath,
	})
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if res.Manifest.ID != "demo" {
		t.Fatalf("manifest id = %q", res.Manifest.ID)
	}
	if _, err := os.Stat(filepath.Join(repo2, "frontend", "admin", "src", "pages", "demo", "list.tsx")); err != nil {
		t.Fatalf("flat page not assembled: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo2, "frontend", "admin", "src", "pages", "demo", "list.test.tsx")); err != nil {
		t.Fatalf("flat page test not assembled: %v", err)
	}
	en, _ := os.ReadFile(filepath.Join(repo2, "frontend", "admin", "src", "locales", "en.json"))
	if !strings.Contains(string(en), `"demo_list"`) || !strings.Contains(string(en), `"Demo level"`) || strings.Contains(string(en), `"Old level"`) {
		t.Fatalf("prefixed locale keys not merged/replaced: %s", en)
	}
	zh, _ := os.ReadFile(filepath.Join(repo2, "frontend", "admin", "src", "locales", "zh.json"))
	if !strings.Contains(string(zh), `"demo_list"`) || !strings.Contains(string(zh), "遗留") {
		t.Fatalf("prefixed locale keys not merged into zh: %s", zh)
	}
}
