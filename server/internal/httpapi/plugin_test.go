package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/server/internal/app"
	apierrors "dragz-admin/server/internal/pkg/errors"
	"dragz-admin/server/internal/pluginstate"
	"dragz-admin/server/internal/store"
	"dragz-admin/server/platform/oauth"
)

// fakeRuntime is a pluginstate.Runtime with observable calls.
type fakeRuntime struct {
	enabled         map[string]bool
	builtin         map[string]bool
	infos           []pluginstate.Info
	listErr         error
	installErr      error
	enableErr       error
	disableErr      error
	installCalls    []string
	enableCalls     []string
	disableCall     []string
	uninstallErr    error
	uninstallCalls  []string
	enableHookCalls int
	enableHookErr   error
}

func (f *fakeRuntime) Enabled(id string) bool { return f.enabled[id] }
func (f *fakeRuntime) Builtin(id string) bool { return f.builtin[id] }

func (f *fakeRuntime) List(context.Context) ([]pluginstate.Info, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.infos, nil
}

func (f *fakeRuntime) Install(_ context.Context, id string) error {
	f.installCalls = append(f.installCalls, id)
	return f.installErr
}

func (f *fakeRuntime) Enable(_ context.Context, id string, hooks ...pluginstate.EnableHook) error {
	f.enableCalls = append(f.enableCalls, id)
	for _, hook := range hooks {
		f.enableHookCalls++
		if f.enableHookErr != nil {
			return f.enableHookErr
		}
		if err := hook(context.Background()); err != nil {
			return err
		}
	}
	return f.enableErr
}

func (f *fakeRuntime) Disable(_ context.Context, id string) error {
	f.disableCall = append(f.disableCall, id)
	return f.disableErr
}

func (f *fakeRuntime) Uninstall(_ context.Context, id string) error {
	f.uninstallCalls = append(f.uninstallCalls, id)
	return f.uninstallErr
}

func newRuntime() *fakeRuntime {
	return &fakeRuntime{enabled: map[string]bool{}, builtin: map[string]bool{}}
}

// newTestContext returns a context wired to a sqlmock database. With no query
// expectations the Casbin reload fails, which is exactly what the handler must
// tolerate: the plugin is already enabled, so a failed reload is only logged.
func newTestContext(t *testing.T, runtime pluginstate.Runtime) *app.Context {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	t.Cleanup(func() { _ = db.Close() })
	return &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db}), Plugins: runtime}
}

func statusRequest(t *testing.T, pluginID string, enabled bool) *http.Request {
	t.Helper()
	body := strings.NewReader(fmt.Sprintf(`{"enabled":%v}`, enabled))
	// The URL is fixed: the plugin ID reaches the handler through pathvar, and
	// an invalid ID must not be able to break URL parsing.
	request := httptest.NewRequest(http.MethodPut, "/api/system/plugins/x/enabled", body)
	request.Header.Set("Content-Type", "application/json")
	return pathvar.WithVars(request, map[string]string{"id": pluginID})
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) envelope {
	t.Helper()
	var body envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestListPluginsHandlerReturnsItems(t *testing.T) {
	runtime := newRuntime()
	runtime.infos = []pluginstate.Info{
		{ID: "system", Name: "系统核心", Builtin: true, Enabled: true, DependsOn: []string{}},
		{ID: "demo", Name: "示例插件", Enabled: false, DependsOn: []string{"system"}, PendingMigrations: 1},
	}
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	listPluginsHandler(ctx)(rec, httptest.NewRequest(http.MethodGet, "/api/system/plugins", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var payload struct {
		Data []pluginstate.Info `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Data) != 2 || payload.Data[1].PendingMigrations != 1 {
		t.Fatalf("payload = %+v, want two plugins", payload.Data)
	}
}

func TestListPluginsHandlerWithoutRuntime(t *testing.T) {
	rec := httptest.NewRecorder()
	listPluginsHandler(&app.Context{})(rec, httptest.NewRequest(http.MethodGet, "/api/system/plugins", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestEnabledPluginsHandlerReturnsOnlyLiveIDs(t *testing.T) {
	runtime := newRuntime()
	runtime.infos = []pluginstate.Info{
		{ID: "system", Builtin: true, Enabled: true},
		{ID: "notice", Enabled: false},
	}
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	enabledPluginsHandler(ctx)(rec, httptest.NewRequest(http.MethodGet, "/api/auth/plugins", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var payload struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Data) != 1 || payload.Data[0] != "system" {
		t.Fatalf("payload = %+v, want [system]", payload.Data)
	}
}

func TestEnabledPluginsHandlerWithoutRuntime(t *testing.T) {
	rec := httptest.NewRecorder()
	enabledPluginsHandler(&app.Context{})(rec, httptest.NewRequest(http.MethodGet, "/api/auth/plugins", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"data":[]`) {
		t.Fatalf("body = %s, want an empty list", rec.Body.String())
	}
}

// The reload after a successful enable is best effort: it must not turn a
// successful enable into an error response.
func TestUpdatePluginStatusEnables(t *testing.T) {
	runtime := newRuntime()
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	updatePluginStatusHandler(ctx)(rec, statusRequest(t, "demo", true))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if len(runtime.enableCalls) != 1 || runtime.enableCalls[0] != "demo" {
		t.Fatalf("enable calls = %v, want [demo]", runtime.enableCalls)
	}
	if len(runtime.disableCall) != 0 {
		t.Fatalf("disable calls = %v, want none", runtime.disableCall)
	}
}

func TestValidateProviderSelection(t *testing.T) {
	registry := oauth.NewRegistry([]oauth.AuthProviderSpec{
		{Type: "github", OwnerPlugin: "social"},
		{Type: "wechat", OwnerPlugin: "social"},
	}, map[string]string{"social": "social.enabledProviders"})
	ctx := &app.Context{AuthProviders: registry, Auth: store.NewAuthRepository(nil)}

	key, payload, errKey := validateProviderSelection(ctx, "social", []string{" github ", "wechat", "github"})
	if errKey != "" || key != "social.enabledProviders" || payload != `["github","wechat"]` {
		t.Fatalf("got (%q, %q, %q), want selection persisted", key, payload, errKey)
	}
	if _, _, errKey := validateProviderSelection(ctx, "social", []string{"unknown"}); errKey != "errors.plugin.provider_invalid" {
		t.Fatalf("invalid provider error key = %q", errKey)
	}
	if _, _, errKey := validateProviderSelection(ctx, "demo", []string{"github"}); errKey != "errors.plugin.selection_not_supported" {
		t.Fatalf("unsupported plugin error key = %q", errKey)
	}
	if _, _, errKey := validateProviderSelection(&app.Context{}, "social", []string{"github"}); errKey != "errors.plugin.selection_not_supported" {
		t.Fatalf("missing registry error key = %q", errKey)
	}
}

func enableWithProvidersRequest(t *testing.T, pluginID string, providers []string) *http.Request {
	t.Helper()
	body, err := json.Marshal(map[string]any{"enabled": true, "providers": providers})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	request := httptest.NewRequest(http.MethodPut, "/api/system/plugins/x/enabled", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	return pathvar.WithVars(request, map[string]string{"id": pluginID})
}

func TestUpdatePluginStatusEnablesWithProviderSelection(t *testing.T) {
	registry := oauth.NewRegistry([]oauth.AuthProviderSpec{
		{Type: "github", OwnerPlugin: "social"},
	}, map[string]string{"social": "social.enabledProviders"})
	runtime := newRuntime()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := &app.Context{
		Auth:          store.NewAuthRepository(&store.DB{DB: db}),
		AuthProviders: registry,
		Plugins:       runtime,
	}
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM sys_config").WithArgs("social.enabledProviders").WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "config_group", "config_key", "name", "value_type", "config_value", "default_value",
			"is_secret", "is_readonly", "tenant_overridable", "effect_mode", "remark", "owner_plugin", "plugin_meta", "updated_at",
		}).AddRow(uint64(1), "basic", "social.enabledProviders", "label", "json", `[]`, `[]`, false, false, false, "immediate", "", "", []byte(`{}`), time.Now()),
	)
	mock.ExpectExec("UPDATE sys_config SET config_value").
		WithArgs(`["github"]`, "social.enabledProviders", uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO sys_config_log").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	rec := httptest.NewRecorder()
	updatePluginStatusHandler(ctx)(rec, enableWithProvidersRequest(t, "social", []string{"github"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if runtime.enableHookCalls != 1 || len(runtime.enableCalls) != 1 {
		t.Fatalf("hooks = %d, enable calls = %v, want one of each", runtime.enableHookCalls, runtime.enableCalls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("config write expectations: %v", err)
	}
}

func TestUpdatePluginStatusRejectsInvalidProviderSelection(t *testing.T) {
	registry := oauth.NewRegistry([]oauth.AuthProviderSpec{
		{Type: "github", OwnerPlugin: "social"},
	}, map[string]string{"social": "social.enabledProviders"})
	runtime := newRuntime()
	ctx := newTestContext(t, runtime)
	ctx.AuthProviders = registry

	rec := httptest.NewRecorder()
	updatePluginStatusHandler(ctx)(rec, enableWithProvidersRequest(t, "social", []string{"google"}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if body := decodeEnvelope(t, rec); body.Code != apierrors.CodeValidation {
		t.Fatalf("code = %d, want %d", body.Code, apierrors.CodeValidation)
	}
	if len(runtime.enableCalls) != 0 || runtime.enableHookCalls != 0 {
		t.Fatal("invalid selection must not call Enable")
	}
}

func TestUpdatePluginStatusMapsSelectionSaveFailure(t *testing.T) {
	registry := oauth.NewRegistry([]oauth.AuthProviderSpec{
		{Type: "github", OwnerPlugin: "social"},
	}, map[string]string{"social": "social.enabledProviders"})
	runtime := newRuntime()
	runtime.enableHookErr = errProviderSelectionSave
	ctx := newTestContext(t, runtime)
	ctx.AuthProviders = registry

	rec := httptest.NewRecorder()
	updatePluginStatusHandler(ctx)(rec, enableWithProvidersRequest(t, "social", []string{"github"}))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if body := decodeEnvelope(t, rec); body.Code != apierrors.CodeInternal {
		t.Fatalf("code = %d, want %d", body.Code, apierrors.CodeInternal)
	}
}

func TestUpdatePluginStatusDisables(t *testing.T) {
	runtime := newRuntime()
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	updatePluginStatusHandler(ctx)(rec, statusRequest(t, "demo", false))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(runtime.disableCall) != 1 || runtime.disableCall[0] != "demo" {
		t.Fatalf("disable calls = %v, want [demo]", runtime.disableCall)
	}
}

func TestUpdatePluginStatusMapsSentinelErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   int
	}{
		{"not found", pluginstate.ErrNotFound, http.StatusNotFound, 40401},
		{"builtin", pluginstate.ErrBuiltin, http.StatusConflict, 40902},
		{"dependency disabled", pluginstate.ErrDependencyDisabled, http.StatusConflict, 40902},
		{"dependency in use", pluginstate.ErrDependencyInUse, http.StatusConflict, 40902},
		{"busy", pluginstate.ErrMigrationBusy, http.StatusConflict, 40902},
		{"migration failed", pluginstate.ErrMigrationFailed, http.StatusInternalServerError, 50000},
		{"unexpected", errors.New("kaboom"), http.StatusInternalServerError, 50000},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runtime := newRuntime()
			runtime.enableErr = testCase.err
			ctx := newTestContext(t, runtime)

			rec := httptest.NewRecorder()
			updatePluginStatusHandler(ctx)(rec, statusRequest(t, "demo", true))

			if rec.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, testCase.wantStatus)
			}
			if body := decodeEnvelope(t, rec); body.Code != testCase.wantCode {
				t.Fatalf("code = %d, want %d", body.Code, testCase.wantCode)
			}
		})
	}
}

func TestUpdatePluginStatusRejectsInvalidID(t *testing.T) {
	runtime := newRuntime()
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	updatePluginStatusHandler(ctx)(rec, statusRequest(t, "BAD ID", true))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if len(runtime.enableCalls) != 0 {
		t.Fatalf("enable must not be called for an invalid ID")
	}
}

func installRequest(t *testing.T, pluginID string) *http.Request {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/system/plugins/x/install", nil)
	return pathvar.WithVars(request, map[string]string{"id": pluginID})
}

func TestInstallPluginHandlerSucceeds(t *testing.T) {
	runtime := newRuntime()
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	installPluginHandler(ctx)(rec, installRequest(t, "demo"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if len(runtime.installCalls) != 1 || runtime.installCalls[0] != "demo" {
		t.Fatalf("install calls = %v, want [demo]", runtime.installCalls)
	}
}

func TestInstallPluginHandlerMapsSentinelErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   int
	}{
		{"not found", pluginstate.ErrNotFound, http.StatusNotFound, 40401},
		{"builtin", pluginstate.ErrBuiltin, http.StatusConflict, 40902},
		{"dependency disabled", pluginstate.ErrDependencyDisabled, http.StatusConflict, 40902},
		{"busy", pluginstate.ErrMigrationBusy, http.StatusConflict, 40902},
		{"migration failed", pluginstate.ErrMigrationFailed, http.StatusInternalServerError, 50000},
		{"unexpected", errors.New("kaboom"), http.StatusInternalServerError, 50000},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runtime := newRuntime()
			runtime.installErr = testCase.err
			ctx := newTestContext(t, runtime)

			rec := httptest.NewRecorder()
			installPluginHandler(ctx)(rec, installRequest(t, "demo"))

			if rec.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, testCase.wantStatus)
			}
			if body := decodeEnvelope(t, rec); body.Code != testCase.wantCode {
				t.Fatalf("code = %d, want %d", body.Code, testCase.wantCode)
			}
		})
	}
}

// uninstallRequest targets DELETE /api/system/plugins/:id; the ID reaches the
// handler through pathvar so an invalid one cannot break URL parsing. The body
// repeats the plugin id: uninstall requires the typed confirmation.
func uninstallRequest(t *testing.T, pluginID string) *http.Request {
	t.Helper()
	request := httptest.NewRequest(http.MethodDelete, "/api/system/plugins/x",
		strings.NewReader(`{"confirm":"`+pluginID+`"}`))
	request.Header.Set("Content-Type", "application/json")
	return pathvar.WithVars(request, map[string]string{"id": pluginID})
}

func TestUninstallPluginHandlerSucceeds(t *testing.T) {
	runtime := newRuntime()
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	uninstallPluginHandler(ctx)(rec, uninstallRequest(t, "demo"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if len(runtime.uninstallCalls) != 1 || runtime.uninstallCalls[0] != "demo" {
		t.Fatalf("uninstall calls = %v, want [demo]", runtime.uninstallCalls)
	}
}

func TestUninstallPluginHandlerMapsSentinelErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   int
	}{
		{"not found", pluginstate.ErrNotFound, http.StatusNotFound, 40401},
		{"builtin", pluginstate.ErrBuiltin, http.StatusConflict, 40902},
		{"still enabled", pluginstate.ErrPluginEnabled, http.StatusConflict, 40902},
		{"dependency in use", pluginstate.ErrDependencyInUse, http.StatusConflict, 40902},
		{"busy", pluginstate.ErrMigrationBusy, http.StatusConflict, 40902},
		{"unexpected", errors.New("kaboom"), http.StatusInternalServerError, 50000},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runtime := newRuntime()
			runtime.uninstallErr = testCase.err
			ctx := newTestContext(t, runtime)

			rec := httptest.NewRecorder()
			uninstallPluginHandler(ctx)(rec, uninstallRequest(t, "demo"))

			if rec.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, testCase.wantStatus)
			}
			if body := decodeEnvelope(t, rec); body.Code != testCase.wantCode {
				t.Fatalf("code = %d, want %d", body.Code, testCase.wantCode)
			}
		})
	}
}

func TestUninstallPluginHandlerRejectsInvalidID(t *testing.T) {
	runtime := newRuntime()
	ctx := newTestContext(t, runtime)

	rec := httptest.NewRecorder()
	uninstallPluginHandler(ctx)(rec, uninstallRequest(t, "BAD ID"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if len(runtime.uninstallCalls) != 0 {
		t.Fatal("uninstall must not be called for an invalid ID")
	}
}

func TestPluginGateBlocksDisabledPlugin(t *testing.T) {
	runtime := newRuntime()
	runtime.enabled["demo"] = false
	ctx := &app.Context{Plugins: runtime}

	called := false
	rec := httptest.NewRecorder()
	pluginGate(ctx, "demo", func(http.ResponseWriter, *http.Request) { called = true })(rec, httptest.NewRequest(http.MethodGet, "/api/demo/ping", nil))

	if called {
		t.Fatal("handler must not run for a disabled plugin")
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if body := decodeEnvelope(t, rec); body.Code != 40401 {
		t.Fatalf("code = %d, want 40401", body.Code)
	}
}

func TestPluginGateAllowsEnabledPlugin(t *testing.T) {
	runtime := newRuntime()
	runtime.enabled["demo"] = true
	ctx := &app.Context{Plugins: runtime}

	called := false
	rec := httptest.NewRecorder()
	pluginGate(ctx, "demo", func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})(rec, httptest.NewRequest(http.MethodGet, "/api/demo/ping", nil))

	if !called || rec.Code != http.StatusOK {
		t.Fatalf("handler must run for an enabled plugin (called=%v status=%d)", called, rec.Code)
	}
}

// A nil runtime means "everything enabled", so a partially initialised binary
// does not 404 the whole API.
func TestPluginGateWithoutRuntimeIsOpen(t *testing.T) {
	called := false
	rec := httptest.NewRecorder()
	pluginGate(&app.Context{}, "demo", func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})(rec, httptest.NewRequest(http.MethodGet, "/api/demo/ping", nil))

	if !called {
		t.Fatal("gate must be open when no runtime is installed")
	}
}

// The two 404 sources must be byte-identical, otherwise the response tells an
// attacker whether a plugin exists but is switched off.
func TestNotFoundHandlerMatchesGateResponse(t *testing.T) {
	runtime := newRuntime()
	ctx := &app.Context{Plugins: runtime}

	gated := httptest.NewRecorder()
	pluginGate(ctx, "demo", func(http.ResponseWriter, *http.Request) {})(gated, httptest.NewRequest(http.MethodGet, "/api/demo/ping", nil))

	unknown := httptest.NewRecorder()
	NotFoundHandler(ctx).ServeHTTP(unknown, httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil))

	if gated.Code != unknown.Code {
		t.Fatalf("status differs: gated=%d unknown=%d", gated.Code, unknown.Code)
	}
	if gated.Body.String() != unknown.Body.String() {
		t.Fatalf("body differs:\n gated=%s\n unknown=%s", gated.Body.String(), unknown.Body.String())
	}
}
