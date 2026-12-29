// Package api wires the kernel, the plugin center and the HTTP handlers
// into a runnable server.
package api

import (
	"context"
	"net/http"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/httpapi"
	"dragz-admin/server/internal/jobs"
	"dragz-admin/server/internal/kernel"
	"dragz-admin/server/internal/pkg/ctxkey"
	"dragz-admin/server/internal/plugin"
	"dragz-admin/server/internal/store"
	"dragz-admin/server/platform/plugincenter"
	"dragz-admin/server/plugins/all"
)

// RegisterRoutes assembles every compiled-in plugin onto the server.
// Route declarations come from plugins; middleware order lives in the kernel;
// middleware implementations come from the platform layer (httpapi).
//
// Startup order matters: the plugin runtime must be up (schema, seeds, catalog,
// migrations) before the router is built, because the route gate reads its
// snapshot and the Casbin policies may have just been seeded.
func RegisterRoutes(server *rest.Server, ctx *app.Context) {
	registry, err := kernel.Build(all.All())
	logx.Must(err)
	jobRegistry, err := kernel.BuildJobRegistry(registry.Plugins(), jobs.CoreDefinitions())
	logx.Must(err)

	schemaDB := ctx.SchemaDB
	if schemaDB == nil {
		schemaDB = ctx.DB
	}
	plugins, err := plugincenter.New(
		store.NewPluginRepository(schemaDB),
		registry.Metas(),
		registry.MigrationSources(),
		registry.Routes(),
	)
	logx.Must(err)
	// The API's job catalog comes from the same registry jobs-runner builds:
	// the handler picker, RunNow validation and list availability all read it.
	ctx.Jobs.SetCatalog(jobRegistry, plugins)
	// The initial administrator is reconciled after core migrations (which
	// create sys_user) and while RunStartup holds the migration lock.
	plugins.SetBootstrapAdmin(ctx.EnsureBootstrapAdmin)
	plugins.SetJobSeeder(func(seedCtx context.Context, enabledPlugins []string) error {
		enabled := make(map[string]bool, len(enabledPlugins))
		for _, id := range enabledPlugins {
			enabled[id] = true
		}
		seeds := make([]store.ScheduledJobSeed, 0, len(jobRegistry.Handlers()))
		for _, def := range jobRegistry.Definitions() {
			if def.PluginID != "" && !enabled[def.PluginID] {
				continue
			}
			name := def.NameZH
			if name == "" {
				name = def.NameEN
			}
			if name == "" {
				name = def.Handler
			}
			seeds = append(seeds, store.ScheduledJobSeed{
				Handler: def.Handler, PluginID: def.PluginID, Name: name,
				CronExpression: def.Cron, Payload: def.Payload,
				TimeoutSeconds: def.TimeoutSeconds, MaxRetries: def.MaxRetries,
				EnabledByDefault: def.EnabledByDefault,
			})
		}
		return store.NewPluginRepository(schemaDB).SyncScheduledJobSeeds(seedCtx, seeds)
	})
	// Plugin bootstrap seeds menu grants for the built-in default tenant. A
	// non-zero tenant is explicit: app_fill_tenant_id no longer defaults to 1.
	startupCtx := ctxkey.WithTenantID(ctxkey.WithRLSBypass(context.Background(), true), 1)
	logx.Must(plugins.RunStartup(startupCtx))
	ctx.Plugins = plugins
	ctx.AuthProviders = registry.AuthProviders()

	// Plugins that own background work (e.g. the notice due-dispatcher) start
	// here, after the runtime snapshot exists so they can gate on Enabled. The
	// returned stop functions run on shutdown via ctx.Close.
	for _, p := range registry.Plugins() {
		if runner, ok := p.(plugin.Runner); ok {
			if stop := runner.Start(ctx); stop != nil {
				ctx.Defer(stop)
			}
		}
	}

	// Every replica keeps its own snapshot, so a toggle served by one replica
	// has to become visible on the others without a restart. The watcher is
	// stopped by app.Context.Close.
	watchCtx, stopWatch := context.WithCancel(context.Background())
	ctx.Defer(stopWatch)
	go plugins.Watch(watchCtx, plugincenter.DefaultWatchInterval)
	go watchPermissionEpoch(watchCtx, ctx)

	// The seed may have inserted permissions and grants; make them effective
	// without requiring a restart.
	logx.Must(ctx.ReloadAuthorization(startupCtx))

	kernel.Register(server, ctx, registry, httpapi.Hooks(ctx))
}

// NotFoundHandler renders the same 404 envelope as a route belonging to a
// disabled plugin, so the two are indistinguishable. Wired in cmd/admin-api via
// rest.WithNotFoundHandler.
func NotFoundHandler(ctx *app.Context) http.Handler {
	return httpapi.NotFoundHandler(ctx)
}

// watchPermissionEpoch keeps this replica's Casbin policy set converging with
// the rest of the fleet: any grant, plan, menu or plugin change publishes a new
// epoch in Redis (see app.ReloadAuthorization), and every replica that observes
// a foreign epoch rebuilds its enforcer within one tick. Without this, a
// revocation served by replica A kept working indefinitely on replica B — the
// 300s permission cache only stores role IDs, the stale enforcer decides.
func watchPermissionEpoch(ctx context.Context, appCtx *app.Context) {
	ticker := time.NewTicker(plugincenter.DefaultWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := appCtx.RefreshAuthorizationIfStale(ctx); err != nil {
				logx.Errorf("refresh authorization epoch: %v", err)
			}
		}
	}
}
