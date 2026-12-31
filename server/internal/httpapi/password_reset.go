package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/mailtemplate"
	"dragz-admin/server/internal/pkg/ctxkey"
	apierrors "dragz-admin/server/internal/pkg/errors"
	pkgi18n "dragz-admin/server/internal/pkg/i18n"
	"dragz-admin/server/internal/sms"
	"dragz-admin/server/internal/smstemplate"
	"dragz-admin/server/internal/store"
	"dragz-admin/server/internal/validation"
	"dragz-admin/server/platform/mailer"
)

// Self-service password recovery lives in 网站配置 → 密码找回 (password.reset.mode).
// Channel resolution is the single source of truth shared by login-challenge
// and both public endpoints: "sms" | "email" | "" ("" means hidden/disabled).
const (
	passwordResetModeConfigKey = "password.reset.mode"

	passwordResetCodePrefix     = "pwd:reset:code:"
	passwordResetCooldownPrefix = "pwd:reset:cooldown:"
	passwordResetAttemptsPrefix = "pwd:reset:attempts:"
	passwordResetDailyPrefix    = "pwd:reset:daily:"

	passwordResetCodeTTLSeconds  = 600
	passwordResetCooldownSeconds = 60
	passwordResetMaxAttempts     = 5
	passwordResetDailyMaxSends   = 10
	passwordResetDailyTTLSeconds = 86400
)

// passwordResetCache is the subset of *redisstore.Redis used here, narrowed so
// unit tests can substitute an in-memory fake.
type passwordResetCache interface {
	ExistsCtx(ctx context.Context, key string) (bool, error)
	GetCtx(ctx context.Context, key string) (string, error)
	SetexCtx(ctx context.Context, key, value string, seconds int) error
	DelCtx(ctx context.Context, keys ...string) (int, error)
	GetDelCtx(ctx context.Context, key string) (string, error)
	IncrCtx(ctx context.Context, key string) (int64, error)
	ExpireCtx(ctx context.Context, key string, seconds int) error
}

type sendPasswordResetCodeRequest struct {
	Target      string `json:"target"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
}

type confirmPasswordResetRequest struct {
	Target      string `json:"target"`
	Code        string `json:"code"`
	NewPassword string `json:"newPassword"`
}

// passwordResetAuth is the AuthRepository surface used by password recovery.
// Narrowing it lets unit tests run multi-step flows without SQL expectations.
type passwordResetAuth interface {
	ConfigValue(ctx context.Context, key string) (string, error)
	LoginSecuritySettings(ctx context.Context) (store.LoginSecuritySettings, error)
	FindActiveUserIDByEmail(ctx context.Context, email string) (uint64, error)
	FindActiveUserIDByMobile(ctx context.Context, mobile string) (uint64, error)
	FindUserByID(ctx context.Context, id uint64) (store.User, error)
	ChangeSelfPassword(ctx context.Context, userID uint64, oldHash, newHash string) error
}

// resolvePasswordResetChannel returns the effective channel for self-service
// password recovery, or "" when the entry must be hidden. A manually selected
// channel never falls back to the other one; only an explicit choice takes effect.
func resolvePasswordResetChannel(ctx context.Context, appCtx *app.Context) string {
	if appCtx == nil || appCtx.Auth == nil {
		return ""
	}
	return resolvePasswordResetChannelAuth(ctx, appCtx, appCtx.Auth)
}

func resolvePasswordResetChannelAuth(ctx context.Context, appCtx *app.Context, auth passwordResetAuth) string {
	if auth == nil {
		return ""
	}
	mode, err := auth.ConfigValue(ctx, passwordResetModeConfigKey)
	if err != nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "sms":
		if appCtx.Sms != nil && appCtx.Sms.Configured(ctx) {
			return "sms"
		}
		return ""
	case "email":
		if appCtx.MailConfigured(ctx) {
			return "email"
		}
		return ""
	default: // "off", empty, or unrecognized legacy value
		return ""
	}
}

func passwordResetTargetKey(kind, channel, target string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(target))))
	return kind + channel + ":" + hex.EncodeToString(digest[:])
}

func passwordResetChannelLabel(channel string) (field, invalidMsg string) {
	if channel == "sms" {
		return "mobile", "errors.mobile_invalid"
	}
	return "email", "errors.email_invalid"
}

func sendPasswordResetCodeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req sendPasswordResetCodeRequest
		if !decode(w, r, &req) {
			return
		}
		sendPasswordResetCode(ctx, ctx.Auth, ctx.Cache, w, r, req)
	}
}

func sendPasswordResetCode(appCtx *app.Context, auth passwordResetAuth, cache passwordResetCache, w http.ResponseWriter, r *http.Request, req sendPasswordResetCodeRequest) {
	reqCtx := r.Context()
	channel := resolvePasswordResetChannelAuth(reqCtx, appCtx, auth)
	if channel == "" {
		fail(w, r, http.StatusForbidden, apierrors.CodeFeatureDisabled, "errors.password_reset_disabled")
		return
	}
	_, invalidMsg := passwordResetChannelLabel(channel)
	target := strings.TrimSpace(req.Target)
	if channel == "sms" {
		target = canonicalMobile(target)
	}
	if (channel == "sms" && validation.ValidateMobile(target) != nil) ||
		(channel == "email" && validation.ValidateEmail(target) != nil) {
		fail(w, r, http.StatusBadRequest, 40001, invalidMsg)
		return
	}
	if auth == nil || cache == nil {
		fail(w, r, http.StatusServiceUnavailable, 50300, "errors.cache_unavailable")
		return
	}

	settings, err := auth.LoginSecuritySettings(reqCtx)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.password_policy_load_failed")
		return
	}
	if settings.CaptchaEnabled {
		if verifyErr := verifyAndConsumeCaptcha(appCtx, reqCtx, req.CaptchaID, req.CaptchaCode); verifyErr != nil {
			msg := "errors.captcha_required"
			reason := "required"
			if errors.Is(verifyErr, errCaptchaInvalid) {
				msg = "errors.captcha_invalid"
				reason = "invalid"
			} else if errors.Is(verifyErr, errCaptchaExpired) {
				msg = "errors.captcha_expired"
				reason = "expired"
			}
			failData(w, r, http.StatusBadRequest, 40002, msg, map[string]any{"captchaError": reason})
			return
		}
	}

	// Cooldown and daily counters key on the target itself (not userID), so an
	// unregistered target experiences the exact same throttling behavior as a
	// registered one and cooldown cannot be used as an account-existence oracle.
	cooldownKey := passwordResetTargetKey(passwordResetCooldownPrefix, channel, target)
	dailyKey := passwordResetTargetKey(passwordResetDailyPrefix, channel, target)
	codeKey := passwordResetTargetKey(passwordResetCodePrefix, channel, target)
	attemptsKey := passwordResetTargetKey(passwordResetAttemptsPrefix, channel, target)

	if onCooldown, _ := cache.ExistsCtx(reqCtx, cooldownKey); onCooldown {
		fail(w, r, http.StatusTooManyRequests, apierrors.CodeRateLimited, "errors.contact_code_cooldown")
		return
	}
	sentToday, _ := cache.IncrCtx(reqCtx, dailyKey)
	if sentToday == 1 {
		_ = cache.ExpireCtx(reqCtx, dailyKey, passwordResetDailyTTLSeconds)
	}
	if sentToday > passwordResetDailyMaxSends {
		fail(w, r, http.StatusTooManyRequests, apierrors.CodeRateLimited, "errors.rate_limited")
		return
	}

	code, err := randomDigits(6)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
		return
	}

	var userID uint64
	var lookupErr error
	if channel == "sms" {
		userID, lookupErr = auth.FindActiveUserIDByMobile(reqCtx, target)
	} else {
		userID, lookupErr = auth.FindActiveUserIDByEmail(reqCtx, target)
	}
	if lookupErr != nil && !isNoRows(lookupErr) {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
		return
	}
	userFound := lookupErr == nil && userID != 0

	if err := cache.SetexCtx(reqCtx, codeKey, code, passwordResetCodeTTLSeconds); err != nil {
		fail(w, r, http.StatusServiceUnavailable, 50300, "errors.cache_unavailable")
		return
	}
	_, _ = cache.DelCtx(reqCtx, attemptsKey)
	_ = cache.SetexCtx(reqCtx, cooldownKey, "1", passwordResetCooldownSeconds)

	// Unknown/disabled contact: still mint a dummy code and start cooldown, but
	// never deliver anything. Response body is byte-identical to a real send.
	if userFound {
		var deliverErr error
		if channel == "sms" {
			deliverErr = deliverPasswordResetSMS(r, appCtx, target, code)
		} else {
			deliverErr = deliverPasswordResetEmail(r, appCtx, target, code)
		}
		if deliverErr != nil {
			_, _ = cache.DelCtx(reqCtx, codeKey)
			_, _ = cache.DelCtx(reqCtx, cooldownKey)
			if errors.Is(deliverErr, mailer.ErrUnconfigured) {
				fail(w, r, http.StatusServiceUnavailable, 50300, "errors.mail_unconfigured")
				return
			}
			if errors.Is(deliverErr, sms.ErrUnconfigured) {
				fail(w, r, http.StatusServiceUnavailable, 50300, "errors.sms_unconfigured")
				return
			}
			fail(w, r, http.StatusBadGateway, 50200, "errors.contact_code_send_failed")
			return
		}
	}

	ok(w, r, map[string]any{
		"success":         true,
		"cooldownSeconds": passwordResetCooldownSeconds,
		"expiresIn":       passwordResetCodeTTLSeconds,
	})
}

func confirmPasswordResetHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req confirmPasswordResetRequest
		if !decode(w, r, &req) {
			return
		}
		confirmPasswordReset(ctx, ctx.Auth, ctx.Cache, w, r, req)
	}
}

func confirmPasswordReset(appCtx *app.Context, auth passwordResetAuth, cache passwordResetCache, w http.ResponseWriter, r *http.Request, req confirmPasswordResetRequest) {
	reqCtx := r.Context()
	channel := resolvePasswordResetChannelAuth(reqCtx, appCtx, auth)
	if channel == "" {
		fail(w, r, http.StatusForbidden, apierrors.CodeFeatureDisabled, "errors.password_reset_disabled")
		return
	}
	_, invalidMsg := passwordResetChannelLabel(channel)
	target := strings.TrimSpace(req.Target)
	code := strings.TrimSpace(req.Code)
	if (channel == "sms" && validation.ValidateMobile(target) != nil) ||
		(channel == "email" && validation.ValidateEmail(target) != nil) {
		fail(w, r, http.StatusBadRequest, 40001, invalidMsg)
		return
	}
	if auth == nil || cache == nil {
		fail(w, r, http.StatusServiceUnavailable, 50300, "errors.cache_unavailable")
		return
	}

	codeKey := passwordResetTargetKey(passwordResetCodePrefix, channel, target)
	attemptsKey := passwordResetTargetKey(passwordResetAttemptsPrefix, channel, target)
	if rawAttempts, _ := cache.GetCtx(reqCtx, attemptsKey); rawAttempts != "" {
		if n, convErr := strconv.Atoi(rawAttempts); convErr == nil && n >= passwordResetMaxAttempts {
			_, _ = cache.DelCtx(reqCtx, codeKey)
			fail(w, r, http.StatusBadRequest, 40001, "errors.contact_code_invalid")
			return
		}
	}

	var userID uint64
	var lookupErr error
	if channel == "sms" {
		userID, lookupErr = auth.FindActiveUserIDByMobile(reqCtx, target)
	} else {
		userID, lookupErr = auth.FindActiveUserIDByEmail(reqCtx, target)
	}
	if lookupErr != nil && !isNoRows(lookupErr) {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
		return
	}
	userFound := lookupErr == nil && userID != 0
	var user store.User
	if userFound {
		user, lookupErr = auth.FindUserByID(reqCtx, userID)
		if lookupErr != nil || !user.Enabled {
			userFound = false
		}
	}

	// Validate password strength BEFORE checking or consuming the OTP so a
	// weak-password typo never burns the user's verification code.
	settings, err := auth.LoginSecuritySettings(reqCtx)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.password_policy_load_failed")
		return
	}
	policyUsername := target
	if userFound {
		policyUsername = user.Username
	}
	if validation.ValidatePassword(req.NewPassword, policyUsername, settings.PasswordMinLength) != nil {
		fail(w, r, http.StatusBadRequest, 40002, "errors.password_invalid")
		return
	}

	stored, err := cache.GetCtx(reqCtx, codeKey)
	if err != nil || stored == "" || code == "" || stored != code || !userFound {
		n, _ := cache.IncrCtx(reqCtx, attemptsKey)
		_ = cache.ExpireCtx(reqCtx, attemptsKey, passwordResetCodeTTLSeconds)
		if n >= passwordResetMaxAttempts {
			_, _ = cache.DelCtx(reqCtx, codeKey)
		}
		_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(req.NewPassword))
		fail(w, r, http.StatusBadRequest, 40001, "errors.contact_code_invalid")
		return
	}

	// Reject an unchanged password without burning the code, so the user can
	// pick another password on the spot.
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.NewPassword)) == nil {
		fail(w, r, http.StatusBadRequest, 40004, "errors.password_same")
		return
	}

	// One-time consumption (atomic GETDEL): two tabs cannot both spend the code.
	consumed, err := cache.GetDelCtx(reqCtx, codeKey)
	if err != nil || consumed != code {
		fail(w, r, http.StatusBadRequest, 40001, "errors.contact_code_invalid")
		return
	}
	_, _ = cache.DelCtx(reqCtx, attemptsKey)

	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.password_process_failed")
		return
	}
	// ChangeSelfPassword already performs CAS on the old hash, bumps
	// token_version, clears must_change_password + login lockout and revokes all
	// active refresh tokens in one transaction — with no is_super_admin filter,
	// so super administrators can also recover their own account here.
	if err := auth.ChangeSelfPassword(reqCtx, user.ID, user.PasswordHash, string(hash)); err != nil {
		if errors.Is(err, store.ErrPasswordConflict) {
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.password_changed_concurrently")
			return
		}
		fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
		return
	}

	annotateAudit(r, "reset_password", "user", strconv.FormatUint(user.ID, 10))
	clearRefreshCookie(w, appCtx)
	if appCtx.WS != nil {
		_ = appCtx.WS.KickUserEverywhere(user.ID)
	}
	ok(w, r, map[string]any{
		"success":         true,
		"reloginRequired": true,
		"username":        user.Username,
	})
}

// deliverPasswordResetEmail renders the built-in password_reset_code template
// (not email_change_code) and records a masked mail log like the contact flow.
func deliverPasswordResetEmail(r *http.Request, ctx *app.Context, to, code string) error {
	if ctx.Mailer == nil {
		return mailer.ErrUnconfigured
	}
	minutes := passwordResetCodeTTLSeconds / 60
	lang := pkgi18n.Lang(r)
	def, override, enabled := loadMailTemplate(r.Context(), ctx.Auth, mailtemplate.CodePasswordReset, lang)
	if !enabled {
		override = nil
	}
	subject, htmlBody, textBody, renderErr := mailtemplate.Render(lang, def, override, map[string]string{
		"site_name":      mailSiteName(r.Context(), ctx.Auth, lang),
		"code":           code,
		"expire_minutes": strconv.Itoa(minutes),
	})
	if renderErr != nil {
		return renderErr
	}
	tenantID, _ := ctxkey.TenantIDFrom(r.Context())
	sentAt := time.Now()
	ref, err := app.SendTrackedMail(r.Context(), ctx.Mailer, mailer.Message{
		To: to, Subject: subject, TextBody: textBody, HTMLBody: htmlBody,
	})
	status := store.MailStatusSent
	message := ""
	if err != nil {
		status = store.MailStatusFailed
		message = err.Error()
		if errors.Is(err, mailer.ErrUnconfigured) {
			status = store.MailStatusSkipped
		}
	}
	if ctx.Tenants != nil {
		_ = ctx.Tenants.LogMail(r.Context(), store.MailLogInput{
			TenantID: tenantID, MailConfigID: ref.ID, MailConfigName: ref.Name, Source: store.MailSourceVerify,
			Recipient: to, Subject: subject,
			Content: maskVerifyCodeInText(textBody, code), Status: status, Error: message,
			SentAt: &sentAt, TemplateCode: def.Code, TemplateLang: mailtemplate.NormalizeLang(lang),
		})
	}
	return err
}

func deliverPasswordResetSMS(r *http.Request, ctx *app.Context, to, code string) error {
	if ctx.Sms == nil {
		return sms.ErrUnconfigured
	}
	minutes := passwordResetCodeTTLSeconds / 60
	lang := pkgi18n.Lang(r)
	siteName := smstemplate.DefaultSiteName(lang)
	if ctx.Auth != nil {
		if value, err := ctx.Auth.EffectiveConfigValue(r.Context(), "system.companyName"); err == nil && strings.TrimSpace(value) != "" {
			siteName = strings.TrimSpace(value)
		}
	}
	return ctx.Sms.SendTemplate(r.Context(), smstemplate.CodePasswordReset, to, lang, map[string]string{
		"site_name":      siteName,
		"code":           code,
		"expire_minutes": strconv.Itoa(minutes),
	})
}
