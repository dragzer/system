package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/captcha"
	apierrors "dragz-admin/server/internal/pkg/errors"
)

const (
	defaultCaptchaTtlMinutes = 5
	captchaRedisPrefix       = "login:captcha:"
	captchaFailRedisPrefix   = "login:fail-count:"
	captchaNeedTTLSeconds    = 1800
)

// shouldRequireCaptcha: the switch is absolute — when enabled, every login attempt requires a captcha.
func shouldRequireCaptcha(enabled bool) bool {
	return enabled
}

type captchaIssueResponse struct {
	CaptchaID    string `json:"captchaId"`
	CaptchaType  string `json:"captchaType"`
	ImageBase64  string `json:"imageBase64"`
	PieceBase64  string `json:"pieceBase64"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	PieceSize    int    `json:"pieceSize"`
	PieceTop     int    `json:"pieceTop"`
	ChallengeLen int    `json:"challengeLen,omitempty"`
	ExpiresIn    int    `json:"expiresIn"`
}

func captchaIssueHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		settings, err := ctx.Auth.LoginSecuritySettings(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.captcha_unavailable")
			return
		}
		// security.captcha.type = 0 turns verification off: refuse to mint a
		// puzzle instead of silently falling back to the slide style.
		if !shouldRequireCaptcha(settings.CaptchaEnabled) {
			fail(w, r, http.StatusForbidden, apierrors.CodeFeatureDisabled, "errors.captcha_disabled")
			return
		}
		kind := captcha.NormalizeKind(settings.CaptchaType)
		ttlSeconds := defaultCaptchaTtlMinutes * 60
		if settings.CaptchaTtlMinutes >= 1 && settings.CaptchaTtlMinutes <= 60 {
			ttlSeconds = settings.CaptchaTtlMinutes * 60
		}
		challenge, err := captcha.Issue(string(kind))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.captcha_generate_failed")
			return
		}
		id := strings.ReplaceAll(uuid.NewString(), "-", "")
		if err := ctx.Cache.SetexCtx(r.Context(), captchaRedisPrefix+id, string(challenge.Answer), ttlSeconds); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.captcha_unavailable")
			return
		}
		ok(w, r, captchaIssueResponse{
			CaptchaID:    id,
			CaptchaType:  string(challenge.Kind),
			ImageBase64:  challenge.ImageBase64,
			PieceBase64:  challenge.PieceBase64,
			Width:        challenge.Width,
			Height:       challenge.Height,
			PieceSize:    challenge.PieceSize,
			PieceTop:     challenge.PieceTop,
			ChallengeLen: challenge.ChallengeLen,
			ExpiresIn:    ttlSeconds,
		})
	}
}

func loginChallengeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		settings, err := ctx.Auth.LoginSecuritySettings(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.login_service_unavailable")
			return
		}
		lockMinutes := settings.LockMinutes
		if lockMinutes <= 0 {
			lockMinutes = 30
		}
		// lockMinutes mirrors security.login.lockMinutes (账号锁定时长) for login UI progress.
		// passwordResetChannel is resolved on every call so 网站配置 → 密码找回
		// edits and mail/SMS default-account changes reflect without a restart.
		ok(w, r, map[string]any{
			"captchaRequired":      shouldRequireCaptcha(settings.CaptchaEnabled),
			"lockMinutes":          lockMinutes,
			"passwordResetChannel": resolvePasswordResetChannel(r.Context(), ctx),
			"passwordMinLength":    settings.PasswordMinLength,
		})
	}
}

func verifyAndConsumeCaptcha(ctx *app.Context, reqCtx context.Context, captchaID, captchaCode string) error {
	id := strings.TrimSpace(captchaID)
	code := strings.TrimSpace(captchaCode)
	if id == "" || code == "" {
		return errCaptchaRequired
	}
	key := captchaRedisPrefix + id
	stored, err := ctx.Cache.GetCtx(reqCtx, key)
	_, _ = ctx.Cache.DelCtx(reqCtx, key)
	if err != nil {
		return errCaptchaInvalid
	}
	// go-zero returns ("", nil) for a missing key: timed out or already consumed.
	if stored == "" {
		return errCaptchaExpired
	}
	if !captcha.Verify([]byte(stored), code) {
		return errCaptchaInvalid
	}
	return nil
}

func clearUnknownFailCount(ctx *app.Context, reqCtx context.Context, username string) {
	name := strings.ToLower(strings.TrimSpace(username))
	if name == "" {
		return
	}
	_, _ = ctx.Cache.DelCtx(reqCtx, captchaFailRedisPrefix+name)
}

func unknownFailCount(ctx *app.Context, reqCtx context.Context, username string) int {
	name := strings.ToLower(strings.TrimSpace(username))
	if name == "" {
		return 0
	}
	value, err := ctx.Cache.GetCtx(reqCtx, captchaFailRedisPrefix+name)
	if err != nil || value == "" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func bumpUnknownFailCount(ctx *app.Context, reqCtx context.Context, username string) int {
	name := strings.ToLower(strings.TrimSpace(username))
	if name == "" {
		return 0
	}
	key := captchaFailRedisPrefix + name
	n, err := ctx.Cache.IncrCtx(reqCtx, key)
	if err != nil {
		return 0
	}
	_ = ctx.Cache.ExpireCtx(reqCtx, key, captchaNeedTTLSeconds)
	return int(n)
}

// Login-flow sentinels, compared with errors.Is by the login handler.
var (
	errCaptchaRequired = errors.New("captcha required")
	errCaptchaInvalid  = errors.New("captcha invalid")
	errCaptchaExpired  = errors.New("captcha expired")
)
