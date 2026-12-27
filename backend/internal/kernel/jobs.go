package kernel

import (
	"fmt"

	"dragz-admin/backend/internal/jobs"
	"dragz-admin/backend/internal/plugin"
)

// BuildJobRegistry assembles the job catalog from core definitions and every
// plugin implementing plugin.Jobber. PluginID is filled from the owning
// plugin's Meta.ID so a plugin cannot claim another owner's prefix. The
// returned registry is shared by admin-api (handler picker, RunNow checks) and
// jobs-runner (scheduler filter, worker dispatch).
func BuildJobRegistry(plugins []plugin.Plugin, core []jobs.JobDefinition) (*jobs.Registry, error) {
	registry := jobs.NewRegistry()
	for _, def := range core {
		if def.PluginID != "" {
			return nil, fmt.Errorf("core job %q must not declare a plugin ID", def.Handler)
		}
		if err := registry.Register(def); err != nil {
			return nil, err
		}
	}
	for _, p := range plugins {
		meta := p.Meta()
		jobber, ok := p.(plugin.Jobber)
		if !ok {
			continue
		}
		for _, def := range jobber.Jobs() {
			if def.PluginID != "" && def.PluginID != meta.ID {
				return nil, fmt.Errorf("plugin %q job %q claims plugin ID %q", meta.ID, def.Handler, def.PluginID)
			}
			def.PluginID = meta.ID
			if err := registry.Register(def); err != nil {
				return nil, fmt.Errorf("plugin %q jobs: %w", meta.ID, err)
			}
		}
	}
	return registry, nil
}
