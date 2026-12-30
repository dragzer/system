package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/server/internal/app"
	apierrors "dragz-admin/server/internal/pkg/errors"
)

// expectLoginSecurityConfig scripts the five sys_config lookups performed by
// AuthRepository.LoginSecuritySettings.
func expectLoginSecurityConfig(mock sqlmock.Sqlmock, captchaType string) {
	mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WithArgs("security.captcha.type").
		WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(captchaType))
	for _, key := range []string{
		"security.captcha.ttlMinutes",
		"security.login.maxAttempts",
		"security.login.lockMinutes",
		"security.password.minLength",
	} {
		mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WithArgs(key).WillReturnError(sql.ErrNoRows)
	}
}

func decodeCaptchaEnvelope(t *testing.T, rec *httptest.ResponseRecorder) (code int, message string, data json.RawMessage) {
	t.Helper()
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v (body=%s)", err, rec.Body.String())
	}
	return env.Code, env.Message, env.Data
}

// security.captcha.type = 0 disables verification; /api/auth/captcha must
// refuse to issue a puzzle instead of returning a slide captcha anyway.
func TestCaptchaIssueRefusesWhenVerificationDisabled(t *testing.T) {
	mock, repo := newSingleSQLMock(t)
	expectLoginSecurityConfig(mock, "0")
	ctx := &app.Context{Auth: repo}

	rec := httptest.NewRecorder()
	captchaIssueHandler(ctx)(rec, httptest.NewRequest(http.MethodGet, "/api/auth/captcha", nil))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d (body=%s)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	code, message, data := decodeCaptchaEnvelope(t, rec)
	if code != apierrors.CodeFeatureDisabled {
		t.Fatalf("code = %d, want %d", code, apierrors.CodeFeatureDisabled)
	}
	if message != "errors.captcha_disabled" {
		t.Fatalf("message = %q, want errors.captcha_disabled", message)
	}
	if len(data) > 0 && string(data) != "null" {
		t.Fatalf("disabled captcha must not return puzzle data: %s", data)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// An unreadable policy must not silently degrade to issuing a slide captcha.
func TestCaptchaIssueFailsClosedWhenSettingsUnreadable(t *testing.T) {
	mock, repo := newSingleSQLMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(prGetConfigValueSQL)).WithArgs("security.captcha.type").
		WillReturnError(sql.ErrConnDone)
	ctx := &app.Context{Auth: repo}

	rec := httptest.NewRecorder()
	captchaIssueHandler(ctx)(rec, httptest.NewRequest(http.MethodGet, "/api/auth/captcha", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d (body=%s)", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	code, message, _ := decodeCaptchaEnvelope(t, rec)
	if code != apierrors.CodeInternal || message != "errors.captcha_unavailable" {
		t.Fatalf("got code=%d message=%q, want %d errors.captcha_unavailable", code, message, apierrors.CodeInternal)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
