package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/server/internal/app"
	apierrors "dragz-admin/server/internal/pkg/errors"
	"dragz-admin/server/internal/plugin"
	"dragz-admin/server/internal/pluginstate"
)

// errProviderSelectionSave marks a failed config write from an enable hook so
// the status handler can report the localized selection error instead of a
// generic internal error.
var errProviderSelectionSave = errors.New("save enable-time provider selection")

// updatePluginEnabledRequest is the plugin-status body. Providers is optional
// and meaningful only when enabling a plugin that declares a selection key.
type updatePluginEnabledRequest struct {
	Enabled   bool      `json:"enabled"`
	Providers *[]string `json:"providers,omitempty"`
}

// validateProviderSelection checks an enable request's provider choices
// against the compiled registry and returns the config key and JSON value to
// persist. An empty error key means the selection is valid.
func validateProviderSelection(ctx *app.Context, pluginID string, chosen []string) (string, string, string) {
	if ctx.AuthProviders == nil || ctx.Auth == nil {
		return "", "", "errors.plugin.selection_not_supported"
	}
	selectionKey := ctx.AuthProviders.SelectionKey(pluginID)
	if selectionKey == "" {
		return "", "", "errors.plugin.selection_not_supported"
	}
	allowed := make(map[string]bool)
	for _, providerType := range ctx.AuthProviders.PluginTypes(pluginID) {
		allowed[providerType] = true
	}
	selected := make([]string, 0, len(chosen))
	seen := make(map[string]bool, len(chosen))
	for _, raw := range chosen {
		providerType := strings.TrimSpace(raw)
		if !allowed[providerType] {
			return "", "", "errors.plugin.provider_invalid"
		}
		if !seen[providerType] {
			seen[providerType] = true
			selected = append(selected, providerType)
		}
	}
	payload, err := json.Marshal(selected)
	if err != nil {
		return "", "", "errors.plugin.invalid_selection"
	}
	return selectionKey, string(payload), ""
}

// pluginGate answers 404 for every route owned by a disabled plugin.
//
// It runs outside authentication (see kernel.wrapRoute) so anonymous and
// authenticated callers get exactly the same response as for a path that never
// existed — a disabled plugin must not be discoverable.
func pluginGate(ctx *app.Context, pluginID string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx.Plugins != nil && !ctx.Plugins.Enabled(pluginID) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.not_found")
			return
		}
		next(w, r)
	}
}

// NotFoundHandler renders the same envelope as pluginGate for paths that match
// no route at all, so the two are indistinguishable.
func NotFoundHandler(ctx *app.Context) http.Handler {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.not_found")
	})
	return localizeHook(ctx)(handler)
}

// enabledPluginsHandler is the login-only view of which plugins are live.
// Unlike listPluginsHandler (platform operator only), every signed-in user can
// read it so the admin shell hides plugin-contributed widgets — e.g. the notice
// bell — as soon as the plugin is disabled. It exposes IDs only, with no
// operator metadata, migration state or error strings.
func enabledPluginsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ids := make([]string, 0)
		if ctx.Plugins == nil {
			ok(w, r, ids)
			return
		}
		items, err := ctx.Plugins.List(r.Context())
		if err != nil {
			logx.WithContext(r.Context()).Errorf("list enabled plugins: %v", err)
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.list_failed")
			return
		}
		for _, item := range items {
			if item.Enabled {
				ids = append(ids, item.ID)
			}
		}
		ok(w, r, ids)
	}
}

func listPluginsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx.Plugins == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.list_failed")
			return
		}
		items, err := ctx.Plugins.List(r.Context())
		if err != nil {
			logx.WithContext(r.Context()).Errorf("list plugins: %v", err)
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.list_failed")
			return
		}
		for i := range items {
			items[i].Name = localizePluginMeta(r, items[i].ID, items[i].Name, true)
			items[i].Description = localizePluginMeta(r, items[i].ID, items[i].Description, false)
			items[i].LastError = localizedStored(r, items[i].LastError)
			if ctx.AuthProviders != nil {
				items[i].ProviderTypes = ctx.AuthProviders.PluginTypes(items[i].ID)
			}
		}
		ok(w, r, items)
	}
}

// installPluginHandler runs migrations and marks the plugin installed without
// enabling it. Enable remains a separate click via updatePluginStatusHandler;
// enable-time choices such as provider selection belong to that step.
func installPluginHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx.Plugins == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}

		pluginID := strings.TrimSpace(pathvarValue(r, "id"))
		if !plugin.ValidID(pluginID) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plugin.invalid_id")
			return
		}

		err := ctx.Plugins.Install(r.Context(), pluginID)
		switch {
		case err == nil:
			requestJobReconcile(ctx, r.Context())
			ok(w, r, map[string]bool{"success": true})
		case errors.Is(err, pluginstate.ErrNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plugin.not_found")
		case errors.Is(err, pluginstate.ErrBuiltin):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.builtin_protected")
		case errors.Is(err, pluginstate.ErrDependencyDisabled):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.dependency_disabled")
		case errors.Is(err, pluginstate.ErrMigrationBusy):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.migration_busy")
		case errors.Is(err, pluginstate.ErrMigrationFailed):
			logx.WithContext(r.Context()).Errorf("plugin %q install migration failed: %v", pluginID, err)
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.migration_failed")
		default:
			logx.WithContext(r.Context()).Errorf("install plugin %q: %v", pluginID, err)
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.install_failed")
		}
	}
}

// pluginUninstallRequest repeats the plugin id as a typed confirmation
// (PLUGIN-DROP-001): uninstall drops the plugin's tables with no backup.
type pluginUninstallRequest struct {
	Confirm string `json:"confirm"`
}

// uninstallPluginHandler drops a disabled plugin's tables, menus and catalog
// row. The service refuses an enabled plugin, so the destructive path is always
// two deliberate steps: disable, then uninstall. The request body must repeat
// the plugin id verbatim (PLUGIN-DROP-001): data recovery relies on the
// operator meaning it, so a stray double-click is not enough.
func uninstallPluginHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx.Plugins == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}

		pluginID := strings.TrimSpace(pathvarValue(r, "id"))
		if !plugin.ValidID(pluginID) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plugin.invalid_id")
			return
		}

		var req pluginUninstallRequest
		if !decode(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.Confirm) != pluginID {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plugin.confirm_mismatch")
			return
		}

		err := ctx.Plugins.Uninstall(r.Context(), pluginID)
		switch {
		case err == nil:
			// The plugin's permission codes just left sys_menu; they must leave
			// the enforcer too, otherwise a role keeps a grant that no longer
			// maps to anything.
			if reloadErr := ctx.ReloadAuthorization(r.Context()); reloadErr != nil {
				logx.WithContext(r.Context()).Errorf("reload authorization after uninstalling plugin %q: %v", pluginID, reloadErr)
			}
			requestJobReconcile(ctx, r.Context())
			ok(w, r, map[string]bool{"success": true})
		case errors.Is(err, pluginstate.ErrNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plugin.not_found")
		case errors.Is(err, pluginstate.ErrBuiltin):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.builtin_protected")
		case errors.Is(err, pluginstate.ErrUnremovable):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.uninstall_protected")
		case errors.Is(err, pluginstate.ErrPluginEnabled):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.enabled_cannot_uninstall")
		case errors.Is(err, pluginstate.ErrDependencyInUse):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.dependency_in_use")
		case errors.Is(err, pluginstate.ErrMigrationBusy):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.migration_busy")
		default:
			logx.WithContext(r.Context()).Errorf("uninstall plugin %q: %v", pluginID, err)
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.uninstall_failed")
		}
	}
}

// updatePluginStatusHandler switches a plugin on or off.
func updatePluginStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx.Plugins == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}

		pluginID := strings.TrimSpace(pathvarValue(r, "id"))
		if !plugin.ValidID(pluginID) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plugin.invalid_id")
			return
		}

		var request updatePluginEnabledRequest
		if !decode(w, r, &request) {
			return
		}

		var hooks []pluginstate.EnableHook
		if request.Enabled && request.Providers != nil {
			selectionKey, selectionJSON, errKey := validateProviderSelection(ctx, pluginID, *request.Providers)
			if errKey != "" {
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, errKey)
				return
			}
			operatorID, _ := currentUserID(r.Context())
			hooks = append(hooks, func(hctx context.Context) error {
				if err := ctx.Auth.UpdateConfig(hctx, selectionKey, selectionJSON, operatorID); err != nil {
					logx.WithContext(hctx).Errorf("save provider selection for plugin %q: %v", pluginID, err)
					return fmt.Errorf("%w: %v", errProviderSelectionSave, err)
				}
				return nil
			})
		}

		var err error
		if request.Enabled {
			err = ctx.Plugins.Enable(r.Context(), pluginID, hooks...)
		} else {
			err = ctx.Plugins.Disable(r.Context(), pluginID)
		}

		switch {
		case errors.Is(err, errProviderSelectionSave):
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.selection_save_failed")
		case err == nil:
			// Both directions change the effective policy set: enabling may
			// have inserted permission buttons and grants, disabling must
			// withdraw that plugin's codes from the enforcer immediately.
			// Best effort: the toggle already committed, and the next reload or
			// restart fixes a transient failure.
			if reloadErr := ctx.ReloadAuthorization(r.Context()); reloadErr != nil {
				logx.WithContext(r.Context()).Errorf("reload authorization after toggling plugin %q: %v", pluginID, reloadErr)
			}
			// A plugin toggle changes which job handlers are live; bump the
			// scheduler epoch so jobs-runner re-filters within its 2s tick.
			requestJobReconcile(ctx, r.Context())
			ok(w, r, map[string]bool{"success": true})
		case errors.Is(err, pluginstate.ErrNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plugin.not_found")
		case errors.Is(err, pluginstate.ErrBuiltin):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.builtin_protected")
		case errors.Is(err, pluginstate.ErrDependencyDisabled):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.dependency_disabled")
		case errors.Is(err, pluginstate.ErrDependencyInUse):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.dependency_in_use")
		case errors.Is(err, pluginstate.ErrMigrationBusy):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.plugin.migration_busy")
		case errors.Is(err, pluginstate.ErrMigrationFailed):
			logx.WithContext(r.Context()).Errorf("plugin %q migration failed: %v", pluginID, err)
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.plugin.migration_failed")
		default:
			logx.WithContext(r.Context()).Errorf("toggle plugin %q: %v", pluginID, err)
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
		}
	}
}

// requestJobReconcile is best-effort: the plugin change already committed and
// jobs-runner's 60s full reconcile corrects a missed signal.
func requestJobReconcile(ctx *app.Context, rctx context.Context) {
	if ctx == nil || ctx.Jobs == nil {
		return
	}
	if err := ctx.Jobs.RequestReconcile(rctx); err != nil {
		logx.WithContext(rctx).Errorf("request job reconcile after plugin change: %v", err)
	}
}
