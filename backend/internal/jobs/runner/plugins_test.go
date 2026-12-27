package runner

import (
	"context"
	"testing"
	"time"

	"dragz-admin/backend/internal/jobs"
)

type fakePluginStatus struct {
	enabled map[string]bool
}

func (f fakePluginStatus) Enabled(id string) bool { return f.enabled[id] }

func TestHandlerAvailableRequiresRegisteredAndEnabled(t *testing.T) {
	registry := jobs.NewRegistry()
	if err := registry.Register(jobs.JobDefinition{
		Handler: "notice.publish_due", PluginID: "notice", Cron: "* * * * *",
		TimeoutSeconds: 60, Run: func(context.Context, jobs.JobEnv, jobs.JobInvocation) (string, error) { return "", nil },
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := registry.Register(jobs.JobDefinition{
		Handler: "cleanup.job_logs", Cron: "0 1 * * *", TimeoutSeconds: 60,
		Run: func(context.Context, jobs.JobEnv, jobs.JobInvocation) (string, error) { return "", nil },
	}); err != nil {
		t.Fatalf("register core: %v", err)
	}

	reconciler := NewReconciler(nil, nil, time.UTC, nil, registry, fakePluginStatus{enabled: map[string]bool{"notice": false}})
	if reconciler.HandlerAvailable("notice.publish_due") {
		t.Fatal("disabled plugin handler must not be available")
	}
	if !reconciler.HandlerAvailable("cleanup.job_logs") {
		t.Fatal("core handler must always be available when registered")
	}
	if reconciler.HandlerAvailable("unknown.handler") {
		t.Fatal("unregistered handler must not be available")
	}

	reconciler.plugins = fakePluginStatus{enabled: map[string]bool{"notice": true}}
	if !reconciler.HandlerAvailable("notice.publish_due") {
		t.Fatal("enabled plugin handler must be available")
	}
}
