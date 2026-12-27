package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

// JobEnv is the explicit dependency bag handed to a job handler. It is a
// whitelist: no *app.Context, no plugin runtime, no arbitrary repositories.
// Core maintenance handlers and plugin Jobbers receive the same shape.
type JobEnv struct {
	// DB is the RLS-bound application identity. Cross-tenant work goes through
	// the existing RLS bypass scope helper.
	DB *store.DB
	// PlatformDB is the BYPASSRLS identity, for handlers that explicitly need
	// platform scope.
	PlatformDB *store.DB
	Repo       *store.AuthRepository
	Secrets    *security.SecretBox
	Tenants    *store.TenantRepository
}

// JobInvocation describes one attempt of one job row.
type JobInvocation struct {
	JobID       uint64
	TriggerType string
	Payload     json.RawMessage
	Attempt     int
}

// JobHandler executes one job definition. Output is recorded in the job log
// (truncated by the executor); error marks the attempt failed.
type JobHandler func(ctx context.Context, env JobEnv, inv JobInvocation) (string, error)

// JobDefinition is a job declared by the core (cleanup.*) or by a plugin via
// the Jobber capability interface. PluginID is filled by the kernel from the
// owning plugin's Meta.ID; a plugin cannot spoof another owner.
type JobDefinition struct {
	Handler          string
	PluginID         string
	NameZH           string
	NameEN           string
	Cron             string
	Payload          json.RawMessage
	TimeoutSeconds   int
	MaxRetries       int
	EnabledByDefault bool
	Run              JobHandler
}

// Registry is the validated catalog of job handlers the current binary knows
// how to execute. Both admin-api (handler picker, RunNow validation, list
// availability) and jobs-runner (scheduler filter, worker dispatch) use the
// same registry.
type Registry struct {
	byHandler map[string]JobDefinition
	order     []string
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{byHandler: make(map[string]JobDefinition)}
}

// Register validates and adds one definition. Validation failures fail
// startup instead of surfacing on the first scheduled trigger.
func (r *Registry) Register(def JobDefinition) error {
	handler := strings.TrimSpace(def.Handler)
	if handler == "" {
		return fmt.Errorf("job handler is empty")
	}
	if handler != def.Handler {
		return fmt.Errorf("job handler %q must not contain surrounding whitespace", def.Handler)
	}
	parts := strings.Split(handler, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("job handler %q must be <namespace>.<action>", handler)
	}
	switch {
	case def.PluginID == "":
		if !strings.HasPrefix(handler, "cleanup.") {
			return fmt.Errorf("core job handler %q must use the reserved cleanup. prefix", handler)
		}
	case def.PluginID == "system":
		return fmt.Errorf("job handler %q: core jobs must leave PluginID empty", handler)
	default:
		if parts[0] != def.PluginID {
			return fmt.Errorf("job handler %q must be prefixed with its plugin ID %q", handler, def.PluginID)
		}
	}
	if def.Run == nil {
		return fmt.Errorf("job handler %q has no Run function", handler)
	}
	if _, err := ParseSchedule(def.Cron); err != nil {
		return fmt.Errorf("job handler %q cron %q: %w", handler, def.Cron, err)
	}
	if def.TimeoutSeconds < 1 || def.TimeoutSeconds > 3600 {
		return fmt.Errorf("job handler %q timeoutSeconds must be between 1 and 3600", handler)
	}
	if def.MaxRetries < 0 || def.MaxRetries > 10 {
		return fmt.Errorf("job handler %q maxRetries must be between 0 and 10", handler)
	}
	if len(def.Payload) > 0 && !json.Valid(def.Payload) {
		return fmt.Errorf("job handler %q default payload is not valid JSON", handler)
	}
	if _, dup := r.byHandler[handler]; dup {
		return fmt.Errorf("duplicate job handler %q", handler)
	}
	r.byHandler[handler] = def
	r.order = append(r.order, handler)
	return nil
}

// Lookup returns the definition for a handler.
func (r *Registry) Lookup(handler string) (JobDefinition, bool) {
	if r == nil {
		return JobDefinition{}, false
	}
	def, ok := r.byHandler[handler]
	return def, ok
}

// Definitions returns every definition in registration order.
func (r *Registry) Definitions() []JobDefinition {
	if r == nil {
		return nil
	}
	out := make([]JobDefinition, 0, len(r.order))
	for _, handler := range r.order {
		out = append(out, r.byHandler[handler])
	}
	return out
}

// Handlers returns the registered handler names in registration order.
func (r *Registry) Handlers() []string {
	if r == nil {
		return []string{}
	}
	return append([]string(nil), r.order...)
}

// SortedHandlers returns handler names sorted, useful for deterministic
// responses and tests.
func (r *Registry) SortedHandlers() []string {
	names := r.Handlers()
	sort.Strings(names)
	return names
}

// CoreDefinitions returns the six built-in cleanup handlers. Their defaults
// mirror the baseline seed (cron, payload, timeout, retries) so a database
// that predates a row gets the same declaration on startup.
func CoreDefinitions() []JobDefinition {
	cleanup := func(handler string) JobHandler {
		return func(ctx context.Context, env JobEnv, inv JobInvocation) (string, error) {
			return RunHandler(ctx, HandlerEnv{
				DB: env.DB, Repo: env.Repo, Secrets: env.Secrets, Tenants: env.Tenants,
			}, store.ScheduledJob{Handler: handler, Payload: inv.Payload})
		}
	}
	return []JobDefinition{
		{
			Handler: "cleanup.refresh_tokens", NameZH: "清理过期登录会话", NameEN: "Purge expired sessions",
			Cron: "15 3 * * *", Payload: json.RawMessage(`{"retentionDays": 7}`),
			TimeoutSeconds: 120, MaxRetries: 1, EnabledByDefault: true, Run: cleanup("cleanup.refresh_tokens"),
		},
		{
			Handler: "cleanup.audit_logs", NameZH: "清理历史审计日志", NameEN: "Purge old audit logs",
			Cron: "30 3 * * 0", Payload: json.RawMessage(`{"retentionDays": 180}`),
			TimeoutSeconds: 300, MaxRetries: 1, EnabledByDefault: true, Run: cleanup("cleanup.audit_logs"),
		},
		{
			Handler: "cleanup.failed_uploads", NameZH: "清理上传失败记录", NameEN: "Purge failed uploads",
			Cron: "45 3 * * *", Payload: json.RawMessage(`{"retentionDays": 7}`),
			TimeoutSeconds: 120, MaxRetries: 1, EnabledByDefault: true, Run: cleanup("cleanup.failed_uploads"),
		},
		{
			Handler: "cleanup.storage_test_files", NameZH: "清理存储测试文件", NameEN: "Purge storage test files",
			Cron: "*/15 * * * *", Payload: json.RawMessage(`{"retentionHours": 1}`),
			TimeoutSeconds: 300, MaxRetries: 3, EnabledByDefault: true, Run: cleanup("cleanup.storage_test_files"),
		},
		{
			Handler: "cleanup.orphan_files", NameZH: "清理孤儿文件", NameEN: "Purge orphan files",
			Cron: "0 4 * * *", Payload: json.RawMessage(`{"maxFiles": 1000, "graceDays": 7, "recycleDays": 30}`),
			TimeoutSeconds: 300, MaxRetries: 1, EnabledByDefault: true, Run: cleanup("cleanup.orphan_files"),
		},
		{
			Handler: "cleanup.job_logs", NameZH: "清理任务执行日志", NameEN: "Purge job attempt logs",
			Cron: "40 3 * * *", Payload: json.RawMessage(`{"retentionDays": 30}`),
			TimeoutSeconds: 120, MaxRetries: 1, EnabledByDefault: true, Run: cleanup("cleanup.job_logs"),
		},
	}
}

// DefaultTimeout returns the execution timeout with the same fallback the
// executor applies to a zero column value.
func DefaultTimeout(timeoutSeconds int) time.Duration {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 60
	}
	return time.Duration(timeoutSeconds) * time.Second
}
