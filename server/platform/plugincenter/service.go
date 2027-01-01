// Package plugincenter owns the runtime state of every compiled-in plugin:
// the catalog rows in sys_plugin, the in-memory snapshot the route gate reads,
// and the enable/disable workflow including its migrations.
//
// It is the only package allowed to combine the plugin contract
// (internal/plugin) with persistence (internal/store) and the migration engine
// (platform/migrate).
package plugincenter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/server/internal/auditlog"
	"dragz-admin/server/internal/kernel"
	"dragz-admin/server/internal/menuperm"
	"dragz-admin/server/internal/pkg/ctxkey"
	pkgi18n "dragz-admin/server/internal/pkg/i18n"
	"dragz-admin/server/internal/plugin"
	"dragz-admin/server/internal/pluginstate"
	"dragz-admin/server/internal/store"
	"dragz-admin/server/platform/migrate"
	"dragz-admin/server/platform/oauth"
)

// legacyPluginMenus maps core-seeded menu codes to the plugin that owns them.
// The owner literal must match plugins/notice/plugin.go adoptLegacyMenuSQL
// and the system_notice seed in the notice plugin's migrations/001_init.sql.
var legacyPluginMenus = map[string]string{
	"system_notice": "notice",
}

const (
	// startupLockTimeout is generous: a cold start may have to run many
	// migrations while another replica finishes its own.
	startupLockTimeout = 60 * time.Second
	// toggleLockTimeout is what an HTTP request is willing to wait.
	toggleLockTimeout = 10 * time.Second
)

// versionPattern keeps migration versions fixed-width so lexical order is
// numeric order. 999 migrations per plugin is far beyond what a plugin needs.
var versionPattern = regexp.MustCompile(`^\d{3}$`)

// Service implements pluginstate.Runtime.
type Service struct {
	repo    store.PluginStore
	engine  *migrate.Engine
	metas   []plugin.Meta
	order   []string
	byID    map[string]plugin.Meta
	sources map[string]migrate.Source
	// routes is the declared route table projected into permission buttons.
	// It is static: the compiled binary defines it.
	routes []menuperm.Route

	// bootstrapAdmin reconciles the initial administrator after core migrations
	// and before the server starts serving. It runs under the startup migration
	// lock so replicas cannot race each other. Nil in tests that do not exercise
	// administrator bootstrap.
	bootstrapAdmin func(context.Context) error
	// jobSeeder inserts default sys_scheduled_job rows for declared jobs of
	// compiled plugins that are enabled (plus core jobs). It never overwrites an
	// existing live row, so administrator edits survive restarts.
	jobSeeder func(ctx context.Context, enabledPlugins []string) error

	state atomic.Pointer[snapshot]
}

type snapshot struct {
	enabled map[string]bool
	builtin map[string]bool
}

var _ pluginstate.Runtime = (*Service)(nil)

// New validates the catalog and migration sources. It does not touch the
// database: RunStartup does that.
func New(repo store.PluginStore, metas []plugin.Meta, sources []plugin.MigrationSource, bounds []kernel.Bound) (*Service, error) {
	if repo == nil {
		return nil, errors.New("plugincenter: nil repository")
	}

	builtin := make(map[string]bool, len(metas))
	for _, meta := range metas {
		builtin[meta.ID] = meta.Builtin
	}

	service := &Service{
		repo:    repo,
		engine:  &migrate.Engine{Store: repo},
		routes:  permissionRoutes(bounds, builtin),
		metas:   make([]plugin.Meta, 0, len(metas)),
		order:   make([]string, 0, len(metas)),
		byID:    make(map[string]plugin.Meta, len(metas)),
		sources: make(map[string]migrate.Source, len(sources)),
	}

	// Menu codes share one global namespace with the core menus, so they are
	// checked here rather than on the first enable: a typo or a copy-pasted
	// code should fail the boot, not a later click.
	menuOwner := make(map[string]string, len(metas))
	for _, meta := range metas {
		if !plugin.ValidID(meta.ID) {
			return nil, fmt.Errorf("plugincenter: invalid plugin ID %q", meta.ID)
		}
		if _, dup := service.byID[meta.ID]; dup {
			return nil, fmt.Errorf("plugincenter: duplicate plugin ID %q", meta.ID)
		}
		if _, err := menuperm.OrderMenus(menuNodes(meta.ID, meta.Menus)); err != nil {
			return nil, fmt.Errorf("plugincenter: plugin %q menus: %w", meta.ID, err)
		}
		for _, menu := range meta.Menus {
			if owner, taken := menuOwner[menu.Code]; taken {
				return nil, fmt.Errorf("plugincenter: plugin %q declares menu %q, which plugin %q already declares",
					meta.ID, menu.Code, owner)
			}
			menuOwner[menu.Code] = meta.ID
		}
		service.byID[meta.ID] = meta
		service.metas = append(service.metas, meta)
		service.order = append(service.order, meta.ID)
	}

	for _, meta := range service.metas {
		for _, dep := range meta.DependsOn {
			if _, ok := service.byID[dep]; !ok {
				return nil, fmt.Errorf("plugincenter: plugin %q depends on unknown plugin %q", meta.ID, dep)
			}
		}
	}

	// Validate declarative audit contributions here as well as in kernel.Build:
	// a malformed code or a label collision must fail startup, not the first
	// INSERT into sys_operation_log.
	contribs := make(map[string]auditlog.Contribution)
	for _, meta := range service.metas {
		c := auditlog.Contribution{}
		for _, e := range meta.AuditModules {
			c.Modules = append(c.Modules, auditlog.Entry{Code: e.Code, ZH: e.ZH, EN: e.EN})
		}
		for _, e := range meta.AuditActions {
			c.Actions = append(c.Actions, auditlog.Entry{Code: e.Code, ZH: e.ZH, EN: e.EN})
		}
		if len(c.Modules) > 0 || len(c.Actions) > 0 {
			contribs[meta.ID] = c
		}
	}
	if _, err := auditlog.BuildCatalog(contribs); err != nil {
		return nil, fmt.Errorf("plugincenter: %w", err)
	}
	if err := validateTenantSettings(service.metas); err != nil {
		return nil, fmt.Errorf("plugincenter: %w", err)
	}

	for _, source := range sources {
		if _, ok := service.byID[source.PluginID]; !ok {
			return nil, fmt.Errorf("plugincenter: migrations declared for unknown plugin %q", source.PluginID)
		}
		if _, dup := service.sources[source.PluginID]; dup {
			return nil, fmt.Errorf("plugincenter: duplicate migration source for %q", source.PluginID)
		}
		files := make([]migrate.File, 0, len(source.Migrations))
		seen := make(map[string]string, len(source.Migrations))
		for _, migration := range source.Migrations {
			version := strings.TrimSpace(migration.Version)
			if !versionPattern.MatchString(version) {
				return nil, fmt.Errorf("plugincenter: %s migration version %q must match ^\\d{3}$",
					source.PluginID, migration.Version)
			}
			if other, dup := seen[version]; dup {
				return nil, fmt.Errorf("plugincenter: %s declares version %q twice (%s and %s)",
					source.PluginID, version, other, migration.Name)
			}
			seen[version] = migration.Name
			if strings.TrimSpace(migration.SQL) == "" {
				return nil, fmt.Errorf("plugincenter: %s/%s has an empty migration body", source.PluginID, version)
			}
			files = append(files, migrate.File{
				Version:  version,
				Name:     strings.TrimSpace(migration.Name),
				SQL:      migration.SQL,
				Checksum: checksum(migration.SQL),
			})
		}
		service.sources[source.PluginID] = migrate.Source{PluginID: source.PluginID, Files: files}
	}

	return service, nil
}

// SetBootstrapAdmin installs the administrator-bootstrap hook that RunStartup
// invokes right after core migrations complete, while the migration lock is
// still held.
func (s *Service) SetBootstrapAdmin(fn func(context.Context) error) {
	s.bootstrapAdmin = fn
}

// SetJobSeeder installs the declarative scheduled-job seed hook. RunStartup
// and Enable call it with the currently enabled plugin IDs.
func (s *Service) SetJobSeeder(fn func(ctx context.Context, enabledPlugins []string) error) {
	s.jobSeeder = fn
}

// enabledPluginIDs lists compiled plugins that are live right now.
func (s *Service) enabledPluginIDs() []string {
	ids := make([]string, 0, len(s.order))
	for _, id := range s.order {
		if s.Enabled(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *Service) seedJobs(ctx context.Context) error {
	if s.jobSeeder == nil {
		return nil
	}
	if err := s.jobSeeder(ctx, s.enabledPluginIDs()); err != nil {
		return fmt.Errorf("seed declared jobs: %w", err)
	}
	return nil
}

// RunStartup brings the database and the runtime snapshot up to date.
//
// Order matters: DDL, then seeds, then the catalog, then migrations for the
// plugins that are enabled. A non-builtin plugin whose migrations fail is
// disabled and reported, but the process keeps booting; a builtin failure is
// fatal because the platform itself would be broken.
func (s *Service) RunStartup(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Schema repair and plugin migrations run as the platform, not as one
	// tenant request. See migrationCtx.
	ctx = migrationCtx(ctx)
	release, err := s.repo.AcquireMigrationLock(ctx, startupLockTimeout)
	if err != nil {
		return fmt.Errorf("plugin startup: %w", err)
	}
	defer release()

	if err := s.repo.Bootstrap(ctx); err != nil {
		return err
	}
	// sys_user exists only after core migrations; reconcile the initial
	// administrator here, under the same migration lock, so a multi-replica
	// start rotates a default password exactly once.
	if s.bootstrapAdmin != nil {
		if err := s.bootstrapAdmin(ctx); err != nil {
			return fmt.Errorf("bootstrap administrator: %w", err)
		}
	}
	if err := s.repo.Seed(ctx); err != nil {
		return err
	}
	if err := s.repo.SyncCatalog(ctx, s.catalogEntries()); err != nil {
		return err
	}
	if err := s.repo.SyncAuditCatalog(ctx, s.auditCatalogEntries()); err != nil {
		return err
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	// Only enabled plugins contribute tenant settings on boot, so an
	// uninstalled plugin stays clean until it is enabled again.
	if err := s.repo.SyncTenantSettings(ctx, s.tenantSettingPlugins(""), s.tenantSettingEntries("")); err != nil {
		return err
	}

	for _, id := range s.order {
		meta := s.byID[id]
		if !s.Enabled(id) {
			continue
		}

		if missing := s.disabledDependencies(id); len(missing) > 0 {
			joined := strings.Join(missing, ", ")
			// The stored value is rendered per request (see httpapi.listPluginsHandler),
			// so the plugin's last error follows the reader's language too.
			stored := pkgi18n.StoredMessage("errors.plugin.dependency_disabled_detail", map[string]any{"Plugins": joined})
			if err := s.repo.SetPluginError(ctx, id, stored); err != nil {
				return err
			}
			if meta.Builtin {
				return fmt.Errorf("plugin %q: disabled dependency: %s", id, joined)
			}
			logx.Errorf("disabling plugin %q: disabled dependency: %s", id, joined)
			if _, err := s.repo.SetPluginEnabled(ctx, id, false); err != nil {
				return err
			}
			if err := s.reload(ctx); err != nil {
				return err
			}
			continue
		}

		source, hasMigrations := s.sources[id]
		if !hasMigrations {
			// Dev seeding can flip enabled=true before any install trace
			// exists. The plugin is live and has no schema to apply, so stamp
			// it installed to keep the admin switch consistent with the
			// runtime (an enabled migration-less plugin counts as installed).
			if !meta.Builtin {
				if _, err := s.repo.MarkPluginInstalled(ctx, id); err != nil {
					return err
				}
			}
			continue
		}
		if err := s.engine.Run(ctx, source); err != nil {
			if meta.Builtin {
				return fmt.Errorf("plugin %q migrations: %w", id, err)
			}
			logx.Errorf("disabling plugin %q after a failed migration: %v", id, err)
			if setErr := s.repo.SetPluginError(ctx, id, err.Error()); setErr != nil {
				logx.Errorf("record plugin %q error: %v", id, setErr)
			}
			if _, setErr := s.repo.SetPluginEnabled(ctx, id, false); setErr != nil {
				return setErr
			}
			if reloadErr := s.reload(ctx); reloadErr != nil {
				return reloadErr
			}
			continue
		}
		// Every file committed: the plugin's schema is live, so it counts as
		// installed even when the flag was set outside Enable (dev seeding).
		if !meta.Builtin {
			if _, err := s.repo.MarkPluginInstalled(ctx, id); err != nil {
				return err
			}
		}
		if err := s.repo.SetPluginError(ctx, id, ""); err != nil {
			logx.Errorf("clear plugin %q error: %v", id, err)
		}
	}

	// Hide menus owned by plugins not compiled into this binary and hand
	// legacy core-seeded rows (system_notice -> notice) to their plugin owner
	// BEFORE the declared-menu sync runs: the sync refuses a code owned by a
	// different plugin, and adoption makes the owner match.
	if err := s.repo.ConvergePluginMenus(ctx, s.order, legacyPluginMenus); err != nil {
		return fmt.Errorf("converge plugin menus: %w", err)
	}
	// Declared menus come after the migrations (an older plugin may still seed
	// its page from SQL) and before the buttons, which attach to the page rows
	// this call creates.
	if err := s.syncPluginMenus(ctx, ""); err != nil {
		return err
	}
	// Runs after every migration so a plugin page created by 001_init.sql
	// already exists when its buttons are attached to it.
	if err := s.syncPermissionMenus(ctx); err != nil {
		return err
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	return s.seedJobs(ctx)
}

// Enabled reports whether the plugin is live. Unknown plugins are treated as
// disabled; before the first reload everything is treated as enabled so a
// misconfigured binary does not 404 the whole API.
func (s *Service) Enabled(pluginID string) bool {
	current := s.state.Load()
	if current == nil {
		return true
	}
	if current.builtin[pluginID] {
		return true
	}
	return current.enabled[pluginID]
}

// Builtin reports whether the plugin is protected from being disabled.
func (s *Service) Builtin(pluginID string) bool {
	current := s.state.Load()
	if current == nil {
		return false
	}
	return current.builtin[pluginID]
}

// List returns every compiled-in plugin with its persisted state.
func (s *Service) List(ctx context.Context) ([]pluginstate.Info, error) {
	records, err := s.repo.ListPlugins(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]store.PluginRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}

	// AUDIT PLUGIN-CACHE-001: one applied-versions query for the whole list
	// instead of one per plugin.
	srcs := make([]migrate.Source, 0, len(s.sources))
	for _, source := range s.sources {
		srcs = append(srcs, source)
	}
	pendingAll, err := s.engine.PendingAll(ctx, srcs)
	if err != nil {
		return nil, err
	}

	// One batched config read for every plugin that declares a selection key,
	// so the enable dialog can prefill the current choice.
	selectionKeys := make([]string, 0, len(s.metas))
	selectionSeen := make(map[string]bool)
	for _, meta := range s.metas {
		if meta.ProviderSelectionKey != "" && !selectionSeen[meta.ProviderSelectionKey] {
			selectionSeen[meta.ProviderSelectionKey] = true
			selectionKeys = append(selectionKeys, meta.ProviderSelectionKey)
		}
	}
	selectionValues := make(map[string]string)
	if len(selectionKeys) > 0 {
		selectionValues, err = s.repo.ConfigValues(ctx, selectionKeys)
		if err != nil {
			return nil, err
		}
	}

	infos := make([]pluginstate.Info, 0, len(s.metas))
	for _, meta := range s.metas {
		record, inCatalog := byID[meta.ID]
		dependsOn := meta.DependsOn
		if dependsOn == nil {
			dependsOn = []string{}
		}
		info := pluginstate.Info{
			ID:                   meta.ID,
			Name:                 meta.Name,
			Version:              meta.Version,
			Description:          meta.Description,
			DependsOn:            dependsOn,
			Builtin:              meta.Builtin,
			NoUninstall:          meta.NoUninstall,
			LastError:            record.LastError,
			ProviderSelectionKey: meta.ProviderSelectionKey,
			SelectedProviders:    []string{},
		}
		if meta.ProviderSelectionKey != "" {
			if selected := oauth.ParseProviderSelection(selectionValues[meta.ProviderSelectionKey]); len(selected) > 0 {
				info.SelectedProviders = selected
			}
		}
		if _, hasMigrations := s.sources[meta.ID]; hasMigrations {
			info.PendingMigrations = pendingAll[meta.ID]
		}
		// Builtin is always installed. Otherwise Installed requires a catalog
		// row: Install stamps installed_at; Enable also stamps it (and legacy
		// rows may only have enabled_at). Applied migrations alone are not
		// enough — after Uninstall the catalog is recreated clean, so the UI
		// must show Available even if a stale migration row somehow remains.
		info.Installed = meta.Builtin ||
			(inCatalog && (!record.InstalledAt.IsZero() || !record.EnabledAt.IsZero()))
		// An uninstalled plugin is dark by definition: a stale catalog row can
		// still carry enabled=true (dev seeding flips the flag before any
		// install trace exists), but the admin switch must default to disabled
		// until Install/Enable stamps the plugin as installed.
		info.Enabled = meta.Builtin || (info.Installed && s.Enabled(meta.ID))
		infos = append(infos, info)
	}
	return infos, nil
}

// Install runs pending migrations and stamps installed_at without enabling.
//
// Menus and permission buttons stay unsynced until Enable: Install only
// materialises schema so the administrator can flip the switch separately.
func (s *Service) Install(ctx context.Context, pluginID string) error {
	meta, ok := s.byID[pluginID]
	if !ok {
		return pluginstate.ErrNotFound
	}
	if meta.Builtin {
		return pluginstate.ErrBuiltin
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	if missing := s.disabledDependencies(pluginID); len(missing) > 0 {
		return fmt.Errorf("%w: %s", pluginstate.ErrDependencyDisabled, strings.Join(missing, ", "))
	}

	release, err := s.repo.AcquireMigrationLock(ctx, toggleLockTimeout)
	if err != nil {
		return lockError(err)
	}
	defer release()

	if err := s.reload(ctx); err != nil {
		return err
	}
	if missing := s.disabledDependencies(pluginID); len(missing) > 0 {
		return fmt.Errorf("%w: %s", pluginstate.ErrDependencyDisabled, strings.Join(missing, ", "))
	}

	// Migrations are schema work: ignore the caller's tenant/RLS session.
	migCtx := migrationCtx(ctx)
	if source, hasMigrations := s.sources[pluginID]; hasMigrations {
		if err := s.engine.Run(migCtx, source); err != nil {
			if setErr := s.repo.SetPluginError(ctx, pluginID, err.Error()); setErr != nil {
				logx.Errorf("record plugin %q error: %v", pluginID, setErr)
			}
			return fmt.Errorf("%w: %v", pluginstate.ErrMigrationFailed, err)
		}
	}

	// Uninstall deletes the catalog row. Re-upsert it so Install after uninstall
	// works without waiting for the next process restart.
	if err := s.repo.SyncCatalog(ctx, []store.PluginCatalogEntry{{
		ID:          meta.ID,
		Name:        meta.Name,
		Version:     meta.Version,
		Description: meta.Description,
		Builtin:     meta.Builtin,
	}}); err != nil {
		return err
	}

	updated, err := s.repo.MarkPluginInstalled(ctx, pluginID)
	if err != nil {
		return err
	}
	if !updated {
		return pluginstate.ErrNotFound
	}
	if err := s.repo.SetPluginError(ctx, pluginID, ""); err != nil {
		logx.Errorf("clear plugin %q error: %v", pluginID, err)
	}
	return s.reload(ctx)
}

// Enable runs the plugin's pending migrations, syncs its declarations, runs
// any enable hooks, then flips it on.
//
// The state is re-checked after the advisory lock is taken, because another
// replica may have changed it in the meantime. Hooks execute after migrations
// created whatever config they need and before the enabled flag flips, so a
// hook failure cannot leave a half-enabled plugin.
func (s *Service) Enable(ctx context.Context, pluginID string, hooks ...pluginstate.EnableHook) error {
	meta, ok := s.byID[pluginID]
	if !ok {
		return pluginstate.ErrNotFound
	}
	if meta.Builtin {
		return pluginstate.ErrBuiltin
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	if s.Enabled(pluginID) {
		return nil
	}
	if missing := s.disabledDependencies(pluginID); len(missing) > 0 {
		return fmt.Errorf("%w: %s", pluginstate.ErrDependencyDisabled, strings.Join(missing, ", "))
	}

	release, err := s.repo.AcquireMigrationLock(ctx, toggleLockTimeout)
	if err != nil {
		return lockError(err)
	}
	defer release()

	if err := s.reload(ctx); err != nil {
		return err
	}
	if s.Enabled(pluginID) {
		return nil
	}
	if missing := s.disabledDependencies(pluginID); len(missing) > 0 {
		return fmt.Errorf("%w: %s", pluginstate.ErrDependencyDisabled, strings.Join(missing, ", "))
	}

	migCtx := migrationCtx(ctx)
	if source, hasMigrations := s.sources[pluginID]; hasMigrations {
		if err := s.engine.Run(migCtx, source); err != nil {
			if setErr := s.repo.SetPluginError(ctx, pluginID, err.Error()); setErr != nil {
				logx.Errorf("record plugin %q error: %v", pluginID, setErr)
			}
			// enabled stays false: the flag is only set after every file
			// committed, so a half-applied plugin is never live.
			return fmt.Errorf("%w: %v", pluginstate.ErrMigrationFailed, err)
		}
	}

	// Before the flag flips: a menu or button sync failure must leave the
	// plugin off rather than half enabled. The migration above may have just
	// created the page these buttons hang under.
	//
	// enabling carries this plugin explicitly: its flag is still false, so
	// "every live plugin" does not include it yet.
	if err := s.syncPluginMenus(ctx, pluginID); err != nil {
		return err
	}
	if err := s.syncPermissionMenus(ctx); err != nil {
		return err
	}

	// Uninstall deletes the catalog row. Re-upsert it here so Install/Enable
	// after an uninstall works without waiting for the next process restart
	// (startup SyncCatalog would otherwise be the only path that recreates it).
	if err := s.repo.SyncCatalog(ctx, []store.PluginCatalogEntry{{
		ID:          meta.ID,
		Name:        meta.Name,
		Version:     meta.Version,
		Description: meta.Description,
		Builtin:     meta.Builtin,
	}}); err != nil {
		return err
	}
	if err := s.repo.SyncTenantSettings(ctx, s.tenantSettingPlugins(pluginID), s.tenantSettingEntries(pluginID)); err != nil {
		return err
	}

	for _, hook := range hooks {
		if hook == nil {
			continue
		}
		if err := hook(ctx); err != nil {
			return err
		}
	}

	updated, err := s.repo.SetPluginEnabled(ctx, pluginID, true)
	if err != nil {
		return err
	}
	if !updated {
		return pluginstate.ErrNotFound
	}
	if err := s.repo.SetPluginError(ctx, pluginID, ""); err != nil {
		logx.Errorf("clear plugin %q error: %v", pluginID, err)
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	return s.seedJobs(ctx)
}

// Disable flips the flag off. It never runs DDL: tables and data stay exactly
// where they are, so re-enabling is instant and lossless.
func (s *Service) Disable(ctx context.Context, pluginID string) error {
	meta, ok := s.byID[pluginID]
	if !ok {
		return pluginstate.ErrNotFound
	}
	if meta.Builtin {
		return pluginstate.ErrBuiltin
	}

	release, err := s.repo.AcquireMigrationLock(ctx, toggleLockTimeout)
	if err != nil {
		return lockError(err)
	}
	defer release()

	if err := s.reload(ctx); err != nil {
		return err
	}
	if inUse := s.enabledDependents(pluginID); len(inUse) > 0 {
		return fmt.Errorf("%w: %s", pluginstate.ErrDependencyInUse, strings.Join(inUse, ", "))
	}

	updated, err := s.repo.SetPluginEnabled(ctx, pluginID, false)
	if err != nil {
		return err
	}
	if !updated {
		return pluginstate.ErrNotFound
	}
	return s.reload(ctx)
}

// Uninstall removes a disabled plugin completely.
//
// Unlike Disable, this is destructive: the plugin's declared tables, its menus
// (pages and the permission buttons hanging under them), its migration
// bookkeeping and its catalog row are deleted in one transaction. The plugin
// stays compiled in, so the next startup's catalog sync re-inserts it as
// disabled and enabling it again replays migration 001 from scratch.
//
// Requiring a disabled plugin keeps the two operations separate: "stop serving
// traffic" and "throw the data away" must never be one click.
func (s *Service) Uninstall(ctx context.Context, pluginID string) error {
	meta, ok := s.byID[pluginID]
	if !ok {
		return pluginstate.ErrNotFound
	}
	if meta.Builtin {
		return pluginstate.ErrBuiltin
	}
	if meta.NoUninstall {
		return pluginstate.ErrUnremovable
	}

	release, err := s.repo.AcquireMigrationLock(ctx, toggleLockTimeout)
	if err != nil {
		return lockError(err)
	}
	defer release()

	// Re-read under the lock: another replica may have enabled it meanwhile.
	if err := s.reload(ctx); err != nil {
		return err
	}
	if s.Enabled(pluginID) {
		return pluginstate.ErrPluginEnabled
	}
	if inUse := s.enabledDependents(pluginID); len(inUse) > 0 {
		return fmt.Errorf("%w: %s", pluginstate.ErrDependencyInUse, strings.Join(inUse, ", "))
	}

	if err := s.repo.UninstallPlugin(ctx, pluginID, meta.DropTables); err != nil {
		return err
	}
	// Recreate a clean catalog row immediately (installed_at/enabled_at NULL,
	// enabled=false) so List reports Available without waiting for the next
	// process restart's SyncCatalog.
	if err := s.repo.SyncCatalog(ctx, []store.PluginCatalogEntry{{
		ID:          meta.ID,
		Name:        meta.Name,
		Version:     meta.Version,
		Description: meta.Description,
		Builtin:     meta.Builtin,
	}}); err != nil {
		return err
	}
	return s.reload(ctx)
}

// DefaultWatchInterval is how often a replica re-reads the plugin state that
// another replica may have changed.
const DefaultWatchInterval = 5 * time.Second

// Watch keeps this replica's snapshot aligned with the database.
//
// Enable/Disable already reload the snapshot of the replica that served the
// request, but every other replica would keep its old view until it restarted.
// Watch closes that gap: it re-reads sys_plugin on a timer, so a toggle becomes
// visible everywhere within one interval.
//
// It polls instead of subscribing to Redis on purpose. go-zero's redis client
// exposes no subscriber, and a poll of a table with one row per compiled-in
// plugin is cheaper than a second connection plus a pub/sub protocol that has
// to handle reconnects and dropped messages. The cost of the remaining window
// is bounded: at worst another replica serves a disabled plugin's routes for
// one interval.
//
// It blocks until ctx is cancelled, so callers run it in a goroutine.
func (s *Service) Watch(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = DefaultWatchInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.reload(ctx); err != nil {
				// A transient database error must not kill the watcher; the
				// next tick retries and the snapshot stays as it was.
				logx.Errorf("watch plugin state: %v", err)
			}
		}
	}
}

// permissionRoutes projects the route table into the button catalog. AnyOf
// codes are included: they are granted through the same mechanism.
func permissionRoutes(bounds []kernel.Bound, builtin map[string]bool) []menuperm.Route {
	routes := make([]menuperm.Route, 0, len(bounds))
	for _, bound := range bounds {
		codes := make([]string, 0, len(bound.Route.AnyOf)+1)
		if bound.Route.Permission != "" {
			codes = append(codes, bound.Route.Permission)
		}
		codes = append(codes, bound.Route.AnyOf...)
		routes = append(routes, menuperm.Route{
			PluginID: bound.PluginID,
			Codes:    codes,
			MenuCode: bound.Route.MenuCode,
			MenuName: bound.Route.MenuName,
			Method:   bound.Route.Method,
			Path:     bound.Route.Path,
			Builtin:  builtin[bound.PluginID],
		})
	}
	return routes
}

// syncPluginMenus upserts the menus every live plugin declares in Meta.Menus
// and retires the ones a plugin dropped from its declarations.
//
// enabling names a plugin that is about to be switched on: its flag is still
// false at this point, so it has to be included by hand. Pass "" when nothing
// is being enabled.
//
// Only live plugins are in scope. A menu row is an installation artifact, like
// the plugin's tables: it appears when the plugin is enabled and stays behind
// when it is disabled, where the menu queries already filter it out by
// plugin_id.
func (s *Service) syncPluginMenus(ctx context.Context, enabling string) error {
	ids := make([]string, 0, len(s.order))
	nodes := make([]menuperm.MenuNode, 0, len(s.order))
	for _, id := range s.order {
		if !s.Enabled(id) && id != enabling {
			continue
		}
		ids = append(ids, id)
		nodes = append(nodes, menuNodes(id, s.byID[id].Menus)...)
	}
	// The ids matter even when nothing is declared: an empty batch is how a
	// plugin tells the platform it has no menus left.
	if len(ids) == 0 {
		return nil
	}
	if err := s.repo.SyncPluginMenus(ctx, ids, nodes); err != nil {
		return fmt.Errorf("sync plugin menus: %w", err)
	}
	// The boot seed ran before plugin migrations, so a plugin-owned page of
	// the default tenant menu set (system_notice) is only visible now; bind it
	// to the free plan like the core-seeded pages that preceded it.
	if err := s.repo.EnsureFreePlanMenus(ctx); err != nil {
		return fmt.Errorf("ensure free plan menus: %w", err)
	}
	return nil
}

// menuNodes projects the plugin contract onto the neutral type this package
// and the store agree on.
func menuNodes(pluginID string, menus []plugin.Menu) []menuperm.MenuNode {
	nodes := make([]menuperm.MenuNode, 0, len(menus))
	for _, menu := range menus {
		nodes = append(nodes, menuperm.MenuNode{
			Code:       menu.Code,
			ParentCode: menu.ParentCode,
			Type:       menu.Type,
			Name:       menu.Name,
			RoutePath:  menu.RoutePath,
			Component:  menu.Component,
			Redirect:   menu.Redirect,
			Icon:       menu.Icon,
			Sort:       menu.Sort,
			PluginID:   pluginID,
		})
	}
	return nodes
}

// syncPermissionMenus makes the button nodes match the route table.
//
// A core route that resolves to no page is a programming error and fails
// startup. A plugin route may legitimately have no page yet (its migration has
// not run), so it is skipped; enabling the plugin re-runs this.
func (s *Service) syncPermissionMenus(ctx context.Context) error {
	index, err := s.repo.MenuCodeIndex(ctx)
	if err != nil {
		return fmt.Errorf("load menu index: %w", err)
	}
	buttons, unresolved := menuperm.Build(s.routes, index)
	for _, item := range unresolved {
		if item.Builtin {
			return fmt.Errorf("permission %q of built-in plugin %q has no owning menu",
				item.Code, item.PluginID)
		}
		logx.Infof("permission %q skipped: plugin %q has no menu yet", item.Code, item.PluginID)
	}
	return s.repo.SyncPermissionMenus(ctx, buttons)
}

// reload rebuilds the in-memory snapshot from the database.
func (s *Service) reload(ctx context.Context) error {
	records, err := s.repo.ListPlugins(ctx)
	if err != nil {
		return fmt.Errorf("reload plugin state: %w", err)
	}

	byID := make(map[string]store.PluginRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	next := &snapshot{
		enabled: make(map[string]bool, len(s.metas)),
		builtin: make(map[string]bool, len(s.metas)),
	}
	// Effective state = compiled plugins ∩ DB rows. A historical sys_plugin
	// row for a plugin absent from this binary is ignored without being
	// rewritten, so switching editions (full -> core -> full) restores the
	// administrator's preference when the plugin returns.
	for _, meta := range s.metas {
		next.builtin[meta.ID] = meta.Builtin
		if meta.Builtin {
			next.enabled[meta.ID] = true
			continue
		}
		next.enabled[meta.ID] = byID[meta.ID].Enabled
	}
	s.state.Store(next)
	return nil
}

func (s *Service) catalogEntries() []store.PluginCatalogEntry {
	entries := make([]store.PluginCatalogEntry, 0, len(s.metas))
	for _, meta := range s.metas {
		entries = append(entries, store.PluginCatalogEntry{
			ID:          meta.ID,
			Name:        meta.Name,
			Version:     meta.Version,
			Description: meta.Description,
			Builtin:     meta.Builtin,
		})
	}
	return entries
}

// auditCatalogEntries projects the core + compiled plugin audit catalogue into
// the rows sys_audit_catalog needs for its CHECK functions. Plugin codes carry
// their owning plugin id; core codes carry an empty owner.
func (s *Service) auditCatalogEntries() []store.AuditCatalogEntry {
	owner := make(map[string]string)
	declared := make([]store.AuditCatalogEntry, 0)
	for _, meta := range s.metas {
		for _, e := range meta.AuditModules {
			owner["module:"+e.Code] = meta.ID
			declared = append(declared, store.AuditCatalogEntry{
				Kind: "module", Code: e.Code, LabelZH: e.ZH, LabelEN: e.EN, OwnerPlugin: meta.ID,
			})
		}
		for _, e := range meta.AuditActions {
			owner["action:"+e.Code] = meta.ID
			declared = append(declared, store.AuditCatalogEntry{
				Kind: "action", Code: e.Code, LabelZH: e.ZH, LabelEN: e.EN, OwnerPlugin: meta.ID,
			})
		}
	}

	seen := make(map[string]bool, len(declared))
	entries := make([]store.AuditCatalogEntry, 0, len(declared)+64)
	for _, e := range auditlog.Modules() {
		key := "module:" + e.Code
		seen[key] = true
		entries = append(entries, store.AuditCatalogEntry{
			Kind: "module", Code: e.Code, LabelZH: e.ZH, LabelEN: e.EN, OwnerPlugin: owner[key],
		})
	}
	for _, e := range auditlog.Actions() {
		key := "action:" + e.Code
		seen[key] = true
		entries = append(entries, store.AuditCatalogEntry{
			Kind: "action", Code: e.Code, LabelZH: e.ZH, LabelEN: e.EN, OwnerPlugin: owner[key],
		})
	}
	for _, e := range declared {
		if !seen[e.Kind+":"+e.Code] {
			entries = append(entries, e)
		}
	}
	return entries
}

// disabledDependencies lists the declared dependencies that are not live.
func (s *Service) disabledDependencies(pluginID string) []string {
	var missing []string
	for _, dep := range s.byID[pluginID].DependsOn {
		if !s.Enabled(dep) {
			missing = append(missing, dep)
		}
	}
	return missing
}

// enabledDependents lists the live plugins that would break if pluginID were
// switched off.
func (s *Service) enabledDependents(pluginID string) []string {
	var users []string
	for _, meta := range s.metas {
		if meta.ID == pluginID || !s.Enabled(meta.ID) {
			continue
		}
		for _, dep := range meta.DependsOn {
			if dep == pluginID {
				users = append(users, meta.ID)
				break
			}
		}
	}
	return users
}

func lockError(err error) error {
	if errors.Is(err, store.ErrMigrationBusy) {
		return pluginstate.ErrMigrationBusy
	}
	return err
}

// migrationCtx is the session plugin DDL/DML runs under.
//
// Install/Enable inherit the caller's request context, which may have no
// tenant (or tenant 0) and no RLS bypass. Legacy migration seeds still INSERT
// into tenant-scoped tables without naming tenant_id, and app_fill_tenant_id
// refuses to guess — that was surfacing as "插件迁移执行失败". Mirror
// RunStartup: bypass RLS and pin tenant 1 (same as SeedPluginRoleMenu).
func migrationCtx(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return ctxkey.WithTenantID(ctxkey.WithRLSBypass(ctx, true), 1)
}

func checksum(script string) string {
	sum := sha256.Sum256([]byte(script))
	return hex.EncodeToString(sum[:])
}
