package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"dragz-admin/backend/internal/jobs"
	"dragz-admin/backend/internal/plugin"
)

type jobPlugin struct {
	meta plugin.Meta
	defs []jobs.JobDefinition
}

func (p jobPlugin) Meta() plugin.Meta      { return p.meta }
func (p jobPlugin) Routes() []plugin.Route { return nil }
func (p jobPlugin) Jobs() []jobs.JobDefinition {
	return p.defs
}

func sampleDef(handler string) jobs.JobDefinition {
	return jobs.JobDefinition{
		Handler: handler, NameZH: "x", Cron: "* * * * *", Payload: json.RawMessage(`{}`),
		TimeoutSeconds: 60, MaxRetries: 1, EnabledByDefault: true,
		Run: func(context.Context, jobs.JobEnv, jobs.JobInvocation) (string, error) { return "", nil },
	}
}

func TestBuildJobRegistryFillsPluginIDAndValidates(t *testing.T) {
	core := jobs.CoreDefinitions()
	registry, err := BuildJobRegistry([]plugin.Plugin{
		jobPlugin{meta: plugin.Meta{ID: "notice", Order: 1}, defs: []jobs.JobDefinition{sampleDef("notice.publish_due")}},
	}, core)
	if err != nil {
		t.Fatalf("BuildJobRegistry: %v", err)
	}
	def, ok := registry.Lookup("notice.publish_due")
	if !ok || def.PluginID != "notice" {
		t.Fatalf("notice job not registered with owner: %+v ok=%v", def, ok)
	}
	for _, handler := range []string{
		"cleanup.refresh_tokens", "cleanup.audit_logs", "cleanup.failed_uploads",
		"cleanup.storage_test_files", "cleanup.orphan_files", "cleanup.job_logs",
	} {
		if _, ok := registry.Lookup(handler); !ok {
			t.Errorf("core handler %q missing from registry", handler)
		}
	}
}

func TestBuildJobRegistryRejectsBadDeclarations(t *testing.T) {
	cases := []struct {
		name string
		core []jobs.JobDefinition
		defs []jobs.JobDefinition
		want string
	}{
		{
			name: "plugin handler without own prefix",
			defs: []jobs.JobDefinition{sampleDef("cleanup.publish_due")},
			want: "must be prefixed with its plugin ID",
		},
		{
			name: "plugin spoofs another owner",
			defs: []jobs.JobDefinition{func() jobs.JobDefinition {
				d := sampleDef("notice.publish_due")
				d.PluginID = "other"
				return d
			}()},
			want: "claims plugin ID",
		},
		{
			name: "core handler outside cleanup prefix",
			core: []jobs.JobDefinition{sampleDef("notice.publish_due")},
			want: "cleanup. prefix",
		},
		{
			name: "duplicate handler",
			defs: []jobs.JobDefinition{sampleDef("notice.publish_due"), sampleDef("notice.publish_due")},
			want: "duplicate job handler",
		},
		{
			name: "invalid cron",
			defs: []jobs.JobDefinition{func() jobs.JobDefinition {
				d := sampleDef("notice.publish_due")
				d.Cron = "not a cron"
				return d
			}()},
			want: "cron",
		},
		{
			name: "nil run",
			defs: []jobs.JobDefinition{func() jobs.JobDefinition {
				d := sampleDef("notice.publish_due")
				d.Run = nil
				return d
			}()},
			want: "no Run function",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildJobRegistry([]plugin.Plugin{
				jobPlugin{meta: plugin.Meta{ID: "notice"}, defs: tc.defs},
			}, tc.core)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
