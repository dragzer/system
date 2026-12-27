// Package pluginapi is the versioned host surface for independently delivered
// compile-time plugins.
//
// Delivery model: a plugin ships as a zip (manifest + backend sources +
// admin frontend pages/locales). The host assembles it into plugins/<id> and
// the admin SPA at build time, then compiles one binary. Runtime enable/disable
// stays in platform/plugincenter — there is no hot load.
//
// The machine-readable contract lives in backend/contracts/engine.json and
// backend/contracts/plugin-manifest.schema.json. Those files are shared with
// the standalone dragzer-build CLI, which does not import this module. The
// constants below are a transitional in-module mirror kept in sync by
// contract_test.go; new code should read the contract files instead.
package pluginapi

// EngineVersion is the host plugin-engine version that pack/assemble and
// manifest.engineRange check against. Bump the major when breaking the
// Plugin / Meta / Route / app.Context / eventbus contracts that plugins use.
const EngineVersion = "1.0.0"

// DefaultEngineRange is written into new manifests when the author does not
// pin a narrower range. It accepts any 1.x host.
const DefaultEngineRange = ">=1.0.0 <2.0.0"

// ManifestSchemaVersion is the highest manifest format version this host
// understands. It corresponds to contracts/plugin-manifest.schema.json.
const ManifestSchemaVersion = 1

// AllowedImportPrefixes lists dragz-admin/backend import paths plugins are
// expected to use after they are assembled into this module. The list is
// documentation + assemble-time guidance; check-imports.sh still enforces
// the hard isolation rules.
var AllowedImportPrefixes = []string{
	"dragz-admin/backend/internal/plugin",
	"dragz-admin/backend/internal/app",
	"dragz-admin/backend/internal/jobs",
	"dragz-admin/backend/internal/store",
	"dragz-admin/backend/internal/pluginstate",
	"dragz-admin/backend/internal/auditlog",
	"dragz-admin/backend/internal/pkg/ctxkey",
	"dragz-admin/backend/internal/pkg/errors",
	"dragz-admin/backend/migrations",
	"dragz-admin/backend/platform/eventbus",
	"dragz-admin/backend/platform/httpx",
}
