// Package all registers every compiled-in plugin. The clean core host only
// registers the builtin system plugin; dragzer-build assemble appends plugin
// imports and entries at the //scaffold:insert marker in a staging tree.
package all

import (
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/plugins/system"
)

// All returns the full plugin list in registration order; the kernel
// re-orders by DependsOn.
func All() []plugin.Plugin {
	return []plugin.Plugin{
		system.Plugin{},
		// scaffold:insert
	}
}
