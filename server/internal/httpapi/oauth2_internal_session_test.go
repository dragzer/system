package httpapi

import (
	"database/sql"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/server/internal/app"
	"dragz-admin/server/internal/security"
	"dragz-admin/server/internal/store"
)

func TestDefaultOAuth2ClientFallback(t *testing.T) {
	ctx := &app.Context{Config: app.ConfigView{AccessExpire: 900, RefreshExpire: 604800}}
	client := defaultOAuth2Client(ctx)
	if client.ClientID != oauth2DefaultClientID || !client.Builtin || client.Scopes != "user_info" ||
		client.AccessTokenValiditySeconds != 900 || client.RefreshTokenValiditySeconds != 604800 {
		t.Fatalf("unexpected fallback client: %+v", client)
	}
	if got := defaultRefreshExpire(ctx); got != 604800 {
		t.Fatalf("defaultRefreshExpire = %d, want 604800", got)
	}
}

func TestIssueInternalSessionUsesOAuth2Ledger(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	clientCols := []string{
		"id", "client_id", "secret", "name", "logo", "description", "status", "user_type",
		"authorized_grant_types", "redirect_uris", "scopes", "auto_approve_scopes", "authorities",
		"access_token_validity_seconds", "refresh_token_validity_seconds", "builtin", "created_at", "updated_at",
	}
	mock.ExpectQuery(`(?s)SELECT .* FROM sys_oauth2_client`).
		WithArgs(oauth2DefaultClientID).
		WillReturnRows(sqlmock.NewRows(clientCols).AddRow(
			int64(1), oauth2DefaultClientID, "", "知序管理后台", "", "", true, "both",
			"authorization_code,refresh_token", "", "user_info", "", "",
			int32(900), int32(604800), true, time.Now(), time.Now(),
		))
	mock.ExpectQuery(`INSERT INTO sys_refresh_token`).
		WithArgs(
			uint64(42), nil, sqlmock.AnyArg(), sqlmock.AnyArg(),
			oauth2DefaultClientID, "user_info", "password", "dev-1", "Chrome",
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(77)))

	ctx := &app.Context{
		Config: app.ConfigView{AccessExpire: 900, RefreshExpire: 604800},
		Auth:   store.NewAuthRepository(&store.DB{DB: db}),
		Tokens: security.NewTokenManager("test-secret", "dragz", 900, 604800),
	}
	req := httptest.NewRequest("POST", "/api/auth/login", nil)
	pair, err := issueInternalSession(ctx, req, 42, "admin", 1, 0, "password", "dev-1", "Chrome")
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ctx.Tokens.ValidateAccess(pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != 42 || claims.SessionID != 77 {
		t.Fatalf("unexpected access claims: %+v", claims)
	}
	if ttl := time.Until(pair.RefreshExpiresAt); ttl < 604700*time.Second || ttl > 604800*time.Second {
		t.Fatalf("refresh ttl out of range: %v", ttl)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestOAuth2UserInfoAllowed(t *testing.T) {
	revoked := sql.NullTime{Time: time.Now(), Valid: true}
	cases := []struct {
		name    string
		session store.RefreshSession
		userID  uint64
		want    bool
	}{
		{"user_info granted", store.RefreshSession{ID: 1, UserID: 42, Scopes: "user_info"}, 42, true},
		{"multi scope", store.RefreshSession{ID: 1, UserID: 42, Scopes: "openid, user_info"}, 42, true},
		{"empty scopes", store.RefreshSession{ID: 1, UserID: 42, Scopes: ""}, 42, false},
		{"other scope", store.RefreshSession{ID: 1, UserID: 42, Scopes: "openid"}, 42, false},
		{"revoked session", store.RefreshSession{ID: 1, UserID: 42, Scopes: "user_info", RevokedAt: revoked}, 42, false},
		{"other user", store.RefreshSession{ID: 1, UserID: 42, Scopes: "user_info"}, 43, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := oauth2UserInfoAllowed(tc.session, tc.userID); got != tc.want {
				t.Fatalf("allowed = %v, want %v", got, tc.want)
			}
		})
	}
}
