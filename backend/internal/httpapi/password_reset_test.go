package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/bcrypt"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/mailer"
)

// ---- in-memory fake of passwordResetCache ----

type fakePRCodeEntry struct {
	value     string
	expiresAt time.Time
}

type fakePasswordResetCache struct {
	mu    sync.Mutex
	items map[string]fakePRCodeEntry
}

func newFakePasswordResetCache() *fakePasswordResetCache {
	return &fakePasswordResetCache{items: map[string]fakePRCodeEntry{}}
}

func (f *fakePasswordResetCache) aliveLocked(key string) bool {
	entry, ok := f.items[key]
	if !ok {
		return false
	}
	if !entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt) {
		delete(f.items, key)
		return false
	}
	return true
}

func (f *fakePasswordResetCache) ExistsCtx(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.aliveLocked(key), nil
}

func (f *fakePasswordResetCache) GetCtx(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.aliveLocked(key) {
		return "", nil
	}
	return f.items[key].value, nil
}

func (f *fakePasswordResetCache) SetexCtx(_ context.Context, key, value string, seconds int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[key] = fakePRCodeEntry{value: value, expiresAt: time.Now().Add(time.Duration(seconds) * time.Second)}
	return nil
}

func (f *fakePasswordResetCache) DelCtx(_ context.Context, keys ...string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, key := range keys {
		if f.aliveLocked(key) {
			n++
		}
		delete(f.items, key)
	}
	return n, nil
}

func (f *fakePasswordResetCache) GetDelCtx(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.aliveLocked(key) {
		return "", nil
	}
	value := f.items[key].value
	delete(f.items, key)
	return value, nil
}

func (f *fakePasswordResetCache) IncrCtx(_ context.Context, key string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	exp := time.Time{}
	if f.aliveLocked(key) {
		entry := f.items[key]
		exp = entry.expiresAt
		v, _ := strconv.ParseInt(entry.value, 10, 64)
		n = v
	}
	n++
	f.items[key] = fakePRCodeEntry{value: strconv.FormatInt(n, 10), expiresAt: exp}
	return n, nil
}

func (f *fakePasswordResetCache) ExpireCtx(_ context.Context, key string, seconds int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.aliveLocked(key) {
		entry := f.items[key]
		entry.expiresAt = time.Now().Add(time.Duration(seconds) * time.Second)
		f.items[key] = entry
	}
	return nil
}

// ---- fake store surface ----

type fakePRAuth struct {
	mode           string
	modeErr        error
	usersByEmail   map[string]store.User
	usersByMobile  map[string]store.User
	security       store.LoginSecuritySettings
	changedUserID  uint64
	changedOldHash string
	changedNewHash string
	changeErr      error
	changeCalls    int
}

func (f *fakePRAuth) ConfigValue(_ context.Context, key string) (string, error) {
	if key == passwordResetModeConfigKey {
		return f.mode, f.modeErr
	}
	return "", store.ErrNotFound
}

func (f *fakePRAuth) LoginSecuritySettings(context.Context) (store.LoginSecuritySettings, error) {
	s := f.security
	if s.PasswordMinLength == 0 {
		s.PasswordMinLength = 8
	}
	return s, nil
}

func (f *fakePRAuth) FindActiveUserIDByEmail(_ context.Context, email string) (uint64, error) {
	u, ok := f.usersByEmail[strings.ToLower(email)]
	if !ok {
		return 0, sql.ErrNoRows
	}
	return u.ID, nil
}

func (f *fakePRAuth) FindActiveUserIDByMobile(_ context.Context, mobile string) (uint64, error) {
	u, ok := f.usersByMobile[mobile]
	if !ok {
		return 0, sql.ErrNoRows
	}
	return u.ID, nil
}

func (f *fakePRAuth) FindUserByID(_ context.Context, id uint64) (store.User, error) {
	for _, u := range f.usersByEmail {
		if u.ID == id {
			return u, nil
		}
	}
	for _, u := range f.usersByMobile {
		if u.ID == id {
			return u, nil
		}
	}
	return store.User{}, sql.ErrNoRows
}

func (f *fakePRAuth) ChangeSelfPassword(_ context.Context, userID uint64, oldHash, newHash string) error {
	f.changeCalls++
	if f.changeErr != nil {
		return f.changeErr
	}
	f.changedUserID = userID
	f.changedOldHash = oldHash
	f.changedNewHash = newHash
	return nil
}

type recordingPasswordResetMailer struct {
	configured bool
	messages   []mailer.Message
	sendErr    error
}

func (m *recordingPasswordResetMailer) Send(_ context.Context, msg mailer.Message) error {
	if m.sendErr != nil {
		return m.sendErr
	}
	m.messages = append(m.messages, msg)
	return nil
}

func (m *recordingPasswordResetMailer) Configured(context.Context) bool { return m.configured }

// ---- sqlmock helpers for single-pass resolvers ----

const prGetConfigValueSQL = `SELECT config_value FROM sys_config WHERE config_key = $1`

func newSingleSQLMock(t *testing.T) (sqlmock.Sqlmock, *store.AuthRepository) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	return mock, store.NewAuthRepository(&store.DB{DB: db})
}

func smsConfiguredRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "name", "provider", "access_key_encrypted", "secret_key_encrypted", "sign_name",
		"template_id", "app_id", "region", "endpoint", "is_default", "enabled", "updated_at",
	}).AddRow(1, "aliyun", "aliyun", "ak", "sk", "sign", "tpl", "", "cn", "https://sms", true, true, time.Now())
}

func TestConfigValueErrorKeyPasswordResetMode(t *testing.T) {
	meta := store.ConfigItem{ValueType: "string"}
	for _, valid := range []string{"off", "sms", "email"} {
		if got := configValueErrorKey(meta, "password.reset.mode", valid); got != "" {
			t.Fatalf("value %q rejected: %s", valid, got)
		}
	}
	for _, bad := range []string{"", "auto", "none", "SMS", "mail"} {
		if got := configValueErrorKey(meta, "password.reset.mode", bad); got != "errors.password_reset_mode_invalid" {
			t.Fatalf("value %q got %q, want errors.password_reset_mode_invalid", bad, got)
		}
	}
}

func TestResolvePasswordResetChannel(t *testing.T) {
	cases := []struct {
		name       string
		mode       string
		missingRow bool
		mailOK     bool
		smsQuery   bool
		smsOK      bool
		want       string
	}{
		{"off hides even when both channels ready", "off", false, true, true, true, ""},
		{"missing mode fails closed", "off", true, true, true, true, ""},
		{"sms ready and selected", "sms", false, true, true, true, "sms"},
		{"sms selected but gateway missing never falls back to email", "sms", false, true, true, false, ""},
		{"email selected and configured", "email", false, true, false, false, "email"},
		{"email selected but unconfigured never falls back to sms", "email", false, false, true, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock, repo := newSingleSQLMock(t)
			if tc.missingRow {
				mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WithArgs("password.reset.mode").WillReturnError(sql.ErrNoRows)
			} else {
				mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WithArgs("password.reset.mode").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(tc.mode))
			}
			if tc.smsQuery {
				if tc.smsOK {
					mock.ExpectQuery("FROM sys_sms_config").WillReturnRows(smsConfiguredRows())
				} else {
					mock.ExpectQuery("FROM sys_sms_config").WillReturnError(sql.ErrNoRows)
				}
			}
			appCtx := &app.Context{Auth: repo, Mailer: &recordingPasswordResetMailer{configured: tc.mailOK}}
			if tc.smsQuery || tc.smsOK {
				appCtx.Sms = app.NewConfigSmsSender(repo, nil)
			}
			got := resolvePasswordResetChannel(context.Background(), appCtx)
			if got != tc.want {
				t.Fatalf("resolvePasswordResetChannel() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoginChallengeExposesPasswordResetChannel(t *testing.T) {
	mock, repo := newSingleSQLMock(t)
	// LoginSecuritySettings reads 4 keys (sql.ErrNoRows falls back to defaults), then mode key.
	for i := 0; i < 4; i++ {
		mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WillReturnError(sql.ErrNoRows)
	}
	mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WithArgs("password.reset.mode").
		WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("email"))
	ctx := &app.Context{Auth: repo, Mailer: &recordingPasswordResetMailer{configured: true}}
	rec := httptest.NewRecorder()
	loginChallengeHandler(ctx)(rec, httptest.NewRequest(http.MethodGet, "/api/auth/login-challenge", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data struct {
			PasswordResetChannel string `json:"passwordResetChannel"`
			PasswordMinLength    int    `json:"passwordMinLength"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Data.PasswordResetChannel != "email" || env.Data.PasswordMinLength != 8 {
		t.Fatalf("unexpected data: %+v", env.Data)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestPasswordResetDisabledAndFormatGuards(t *testing.T) {
	// Handlers pass ctx.Auth to the internal helpers; exercise those directly so a
	// fake store suffices while ctx.Cache stays nil (must never be touched).
	appCtx := &app.Context{}
	for _, tc := range []struct {
		name string
		body string
		send bool
	}{
		{"send disabled", `{"target":"a@b.com"}`, true},
		{"confirm disabled", `{"target":"a@b.com","code":"123456","newPassword":"NewPass2@b"}`, false},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/password-reset", nil)
		auth := &fakePRAuth{mode: "off"}
		if tc.send {
			sendPasswordResetCode(appCtx, auth, nil, rec, req, sendPasswordResetCodeRequest{Target: "a@b.com"})
		} else {
			confirmPasswordReset(appCtx, auth, nil, rec, req, confirmPasswordResetRequest{Target: "a@b.com", Code: "123456", NewPassword: "NewPass2@b"})
		}
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s status = %d body=%s, want 403", tc.name, rec.Code, rec.Body.String())
		}
		var env struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if env.Code != 50301 {
			t.Fatalf("business code = %d, want 50301 CodeFeatureDisabled", env.Code)
		}
	}

	// sms mode with a valid fake SMS sender still rejects an email target before cache.
	// Use an appCtx with Sms configured via sqlmock to test the real resolver + format branch.
	mock, repo := newSingleSQLMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WithArgs("password.reset.mode").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("sms"))
	mock.ExpectQuery("FROM sys_sms_config").WillReturnRows(smsConfiguredRows())
	ctx := &app.Context{Auth: repo, Sms: app.NewConfigSmsSender(repo, nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/password-reset/send-code", strings.NewReader(`{"target":"a@b.com"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	sendPasswordResetCodeHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s, want 400 invalid mobile", rec.Code, rec.Body.String())
	}
}

func TestSendAndConfirmPasswordResetEmailFlow(t *testing.T) {
	oldHashBytes, _ := bcrypt.GenerateFromPassword([]byte("OldPass1!a"), bcrypt.DefaultCost)
	oldHash := string(oldHashBytes)
	const target = "alice@example.com"

	appCtx := &app.Context{}
	auth := &fakePRAuth{
		mode: "email",
		usersByEmail: map[string]store.User{
			target: {ID: 42, Username: "alice", PasswordHash: oldHash, Enabled: true},
		},
	}
	mailerStub := &recordingPasswordResetMailer{configured: true}
	// Route resolver mail checks through appCtx: resolverAuth reads appCtx.Mailer.
	appCtx.Mailer = mailerStub
	// resolvePasswordResetChannelAuth checks appCtx.MailConfigured and appCtx.Sms.
	fake := newFakePasswordResetCache()

	sendReq := httptest.NewRequest(http.MethodPost, "/api/auth/password-reset/send-code", nil)
	rec := httptest.NewRecorder()
	sendPasswordResetCode(appCtx, auth, fake, rec, sendReq, sendPasswordResetCodeRequest{Target: target})
	if rec.Code != http.StatusOK {
		t.Fatalf("send status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(mailerStub.messages) != 1 {
		t.Fatalf("mail count = %d, want 1", len(mailerStub.messages))
	}
	msg := mailerStub.messages[0]
	codeKey := passwordResetTargetKey(passwordResetCodePrefix, "email", target)
	code, _ := fake.GetCtx(context.Background(), codeKey)
	if code == "" || !strings.Contains(msg.TextBody, code) {
		t.Fatalf("sent mail does not carry generated code %q: %q", code, msg.TextBody)
	}
	if strings.Contains(msg.Subject, "邮箱") && !strings.Contains(msg.Subject, "重置密码") {
		// Subject must be the password-reset template, not email_change_code.
		t.Fatalf("unexpected subject %q", msg.Subject)
	}

	// Cooldown applies even with a case-variant email.
	coolRec := httptest.NewRecorder()
	sendPasswordResetCode(appCtx, auth, fake, coolRec, sendReq, sendPasswordResetCodeRequest{Target: "ALICE@example.com"})
	if coolRec.Code != http.StatusTooManyRequests || len(mailerStub.messages) != 1 {
		t.Fatalf("cooldown status = %d mails = %d, want 429 and 1 mail", coolRec.Code, len(mailerStub.messages))
	}

	// Unknown contact gets identical 200 body, but zero mail.
	unknownTarget := "ghost@example.com"
	ghostRec := httptest.NewRecorder()
	sendPasswordResetCode(appCtx, auth, fake, ghostRec, sendReq, sendPasswordResetCodeRequest{Target: unknownTarget})
	if ghostRec.Code != http.StatusOK || ghostRec.Body.String() != rec.Body.String() {
		t.Fatalf("unknown target body/status differs: %d %s vs %d %s", ghostRec.Code, ghostRec.Body.String(), rec.Code, rec.Body.String())
	}
	if len(mailerStub.messages) != 1 {
		t.Fatal("mail must never be delivered for an unknown account")
	}

	// Weak password fails without burning the code.
	weakRec := httptest.NewRecorder()
	confirmPasswordReset(appCtx, auth, fake, weakRec, sendReq, confirmPasswordResetRequest{Target: target, Code: code, NewPassword: "123"})
	if weakRec.Code != http.StatusBadRequest {
		t.Fatalf("weak password status = %d, want 400", weakRec.Code)
	}
	if got, _ := fake.GetCtx(context.Background(), codeKey); got != code {
		t.Fatal("weak password must not consume the verification code")
	}

	// Same-as-old password also leaves the code intact for a retry.
	sameRec := httptest.NewRecorder()
	confirmPasswordReset(appCtx, auth, fake, sameRec, sendReq, confirmPasswordResetRequest{Target: target, Code: code, NewPassword: "OldPass1!a"})
	if sameRec.Code != http.StatusBadRequest {
		t.Fatalf("same password status = %d, want 400", sameRec.Code)
	}
	if got, _ := fake.GetCtx(context.Background(), codeKey); got != code {
		t.Fatal("same-as-old password must not consume the verification code")
	}

	// Valid new password persists via CAS ChangeSelfPassword and consumes code once.
	okRec := httptest.NewRecorder()
	confirmPasswordReset(appCtx, auth, fake, okRec, sendReq, confirmPasswordResetRequest{Target: target, Code: code, NewPassword: "NewPass2@b"})
	if okRec.Code != http.StatusOK {
		t.Fatalf("confirm status = %d body=%s, want 200", okRec.Code, okRec.Body.String())
	}
	if auth.changeCalls != 1 || auth.changedUserID != 42 || auth.changedOldHash != oldHash {
		t.Fatalf("ChangeSelfPassword call = (%d, %d, %q)", auth.changeCalls, auth.changedUserID, auth.changedOldHash)
	}
	if bcrypt.CompareHashAndPassword([]byte(auth.changedNewHash), []byte("NewPass2@b")) != nil {
		t.Fatal("persisted hash must be bcrypt of new password")
	}
	if got, _ := fake.GetCtx(context.Background(), codeKey); got != "" {
		t.Fatal("consumed code must be deleted from cache")
	}

	// Replay with the same code fails without another DB update.
	replayRec := httptest.NewRecorder()
	confirmPasswordReset(appCtx, auth, fake, replayRec, sendReq, confirmPasswordResetRequest{Target: target, Code: code, NewPassword: "AnotherPass3#c"})
	if replayRec.Code != http.StatusBadRequest || auth.changeCalls != 1 {
		t.Fatalf("replay status = %d changeCalls = %d, want 400 and 1", replayRec.Code, auth.changeCalls)
	}
}

func TestSendPasswordResetRollsBackKeysOnDeliveryFailure(t *testing.T) {
	appCtx := &app.Context{}
	mailerStub := &recordingPasswordResetMailer{configured: true, sendErr: mailer.ErrUnconfigured}
	appCtx.Mailer = mailerStub
	auth := &fakePRAuth{
		mode:         "email",
		usersByEmail: map[string]store.User{"a@b.com": {ID: 7, Username: "a", Enabled: true}},
	}
	fake := newFakePasswordResetCache()
	rec := httptest.NewRecorder()
	sendPasswordResetCode(appCtx, auth, fake, rec, httptest.NewRequest(http.MethodPost, "/api/auth/password-reset/send-code", nil), sendPasswordResetCodeRequest{Target: "a@b.com"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 on unconfigured mail at send time", rec.Code)
	}
	codeKey := passwordResetTargetKey(passwordResetCodePrefix, "email", "a@b.com")
	coolKey := passwordResetTargetKey(passwordResetCooldownPrefix, "email", "a@b.com")
	if ok, _ := fake.ExistsCtx(context.Background(), codeKey); ok {
		t.Fatal("code key must roll back after failed delivery")
	}
	if ok, _ := fake.ExistsCtx(context.Background(), coolKey); ok {
		t.Fatal("cooldown must roll back after failed delivery")
	}
}

func TestConfirmPasswordResetFiveAttemptsInvalidatesCode(t *testing.T) {
	const target = "alice@example.com"
	oldHashBytes, _ := bcrypt.GenerateFromPassword([]byte("OldPass1!a"), bcrypt.DefaultCost)
	appCtx := &app.Context{Mailer: &recordingPasswordResetMailer{configured: true}}
	auth := &fakePRAuth{
		mode:         "email",
		usersByEmail: map[string]store.User{target: {ID: 42, Username: "alice", PasswordHash: string(oldHashBytes), Enabled: true}},
	}
	fake := newFakePasswordResetCache()
	codeKey := passwordResetTargetKey(passwordResetCodePrefix, "email", target)
	_ = fake.SetexCtx(context.Background(), codeKey, "654321", passwordResetCodeTTLSeconds)

	for i := 1; i <= 5; i++ {
		rec := httptest.NewRecorder()
		confirmPasswordReset(appCtx, auth, fake, rec, httptest.NewRequest(http.MethodPost, "/api/auth/password-reset/confirm", nil), confirmPasswordResetRequest{
			Target: target, Code: "000000", NewPassword: "NewPass2@b",
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d status = %d, want 400", i, rec.Code)
		}
	}
	if got, _ := fake.GetCtx(context.Background(), codeKey); got != "" {
		t.Fatal("code must be invalidated after 5 wrong attempts")
	}
	rec := httptest.NewRecorder()
	confirmPasswordReset(appCtx, auth, fake, rec, httptest.NewRequest(http.MethodPost, "/api/auth/password-reset/confirm", nil), confirmPasswordResetRequest{
		Target: target, Code: "654321", NewPassword: "NewPass2@b",
	})
	if rec.Code != http.StatusBadRequest || auth.changeCalls != 0 {
		t.Fatalf("code after lockout must fail without changing password")
	}
}

func TestConfirmPasswordResetCASConflict(t *testing.T) {
	const target = "alice@example.com"
	oldHashBytes, _ := bcrypt.GenerateFromPassword([]byte("OldPass1!a"), bcrypt.DefaultCost)
	appCtx := &app.Context{Mailer: &recordingPasswordResetMailer{configured: true}}
	auth := &fakePRAuth{
		mode:         "email",
		usersByEmail: map[string]store.User{target: {ID: 42, Username: "alice", PasswordHash: string(oldHashBytes), Enabled: true}},
		changeErr:    store.ErrPasswordConflict,
	}
	fake := newFakePasswordResetCache()
	codeKey := passwordResetTargetKey(passwordResetCodePrefix, "email", target)
	_ = fake.SetexCtx(context.Background(), codeKey, "654321", passwordResetCodeTTLSeconds)
	rec := httptest.NewRecorder()
	confirmPasswordReset(appCtx, auth, fake, rec, httptest.NewRequest(http.MethodPost, "/api/auth/password-reset/confirm", nil), confirmPasswordResetRequest{
		Target: target, Code: "654321", NewPassword: "NewPass2@b",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("CAS conflict status = %d body=%s, want 409", rec.Code, rec.Body.String())
	}
}
