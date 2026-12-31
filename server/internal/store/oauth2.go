package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	sqlcstore "dragz-admin/server/internal/store/sqlc"
)

// OAuth2Client is one registered client of this system acting as an
// authorization server. Secret stays encrypted at this layer; the HTTP layer
// decrypts it only for the edit form (原文回显).
type OAuth2Client struct {
	ID          uint64 `json:"id"`
	ClientID    string `json:"clientId"`
	Secret      string `json:"secret"`
	Logo        string `json:"logo"`
	Description string `json:"description"`
	Status      bool   `json:"status"`
	// Enabled mirrors Status for the console's list-operable switch column.
	Enabled                     bool      `json:"enabled"`
	UserType                    string    `json:"userType"`
	AuthorizedGrantTypes        string    `json:"authorizedGrantTypes"`
	RedirectURIs                string    `json:"redirectUris"`
	Scopes                      string    `json:"scopes"`
	AutoApproveScopes           string    `json:"autoApproveScopes"`
	Authorities                 string    `json:"authorities"`
	AccessTokenValiditySeconds  int32     `json:"accessTokenValiditySeconds"`
	RefreshTokenValiditySeconds int32     `json:"refreshTokenValiditySeconds"`
	Builtin                     bool      `json:"builtin"`
	CreatedAt                   time.Time `json:"createdAt"`
	UpdatedAt                   time.Time `json:"updatedAt"`
}

// SaveOAuth2ClientInput carries the validated fields for create/update.
type SaveOAuth2ClientInput struct {
	ClientID                    string
	Secret                      string
	Logo                        string
	Description                 string
	Status                      bool
	UserType                    string
	AuthorizedGrantTypes        string
	RedirectURIs                string
	Scopes                      string
	AutoApproveScopes           string
	Authorities                 string
	AccessTokenValiditySeconds  int32
	RefreshTokenValiditySeconds int32
}

// OAuth2Code is the payload bound to a one-time authorization code.
type OAuth2Code struct {
	UserID   uint64
	UserType string
	Scopes   string
	State    string
}

// OAuth2RefreshSession is a refresh session resolved by token hash, including
// the client and scopes bound at issuance.
type OAuth2RefreshSession struct {
	ID        uint64
	UserID    uint64
	TenantID  sql.NullInt64
	Username  string
	TokenHash string
	FamilyID  string
	ClientID  string
	Scopes    string
	ExpiresAt time.Time
	RevokedAt sql.NullTime
}

var (
	// ErrOAuth2ClientProtected means the built-in default client may not be
	// disabled or deleted.
	ErrOAuth2ClientProtected = errors.New("oauth2 client is protected")
	// ErrOAuth2CodeInvalid means the code is unknown, expired, consumed or
	// bound to a different client or redirect_uri.
	ErrOAuth2CodeInvalid = errors.New("oauth2 authorization code is invalid")
)

func mapOAuth2Client(row sqlcstore.ListOAuth2ClientsRow) OAuth2Client {
	return OAuth2Client{
		ID: uint64(row.ID), ClientID: row.ClientID, Secret: row.Secret,
		Logo: row.Logo, Description: row.Description, Status: row.Status, Enabled: row.Status,
		UserType:             row.UserType,
		AuthorizedGrantTypes: row.AuthorizedGrantTypes, RedirectURIs: row.RedirectUris,
		Scopes: row.Scopes, AutoApproveScopes: row.AutoApproveScopes, Authorities: row.Authorities,
		AccessTokenValiditySeconds:  row.AccessTokenValiditySeconds,
		RefreshTokenValiditySeconds: row.RefreshTokenValiditySeconds,
		Builtin:                     row.Builtin, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func mapOAuth2ClientByID(row sqlcstore.GetOAuth2ClientByIDRow) OAuth2Client {
	return OAuth2Client{
		ID: uint64(row.ID), ClientID: row.ClientID, Secret: row.Secret,
		Logo: row.Logo, Description: row.Description, Status: row.Status, Enabled: row.Status,
		UserType:             row.UserType,
		AuthorizedGrantTypes: row.AuthorizedGrantTypes, RedirectURIs: row.RedirectUris,
		Scopes: row.Scopes, AutoApproveScopes: row.AutoApproveScopes, Authorities: row.Authorities,
		AccessTokenValiditySeconds:  row.AccessTokenValiditySeconds,
		RefreshTokenValiditySeconds: row.RefreshTokenValiditySeconds,
		Builtin:                     row.Builtin, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func mapOAuth2ClientByClientID(row sqlcstore.GetOAuth2ClientByClientIDRow) OAuth2Client {
	return OAuth2Client{
		ID: uint64(row.ID), ClientID: row.ClientID, Secret: row.Secret,
		Logo: row.Logo, Description: row.Description, Status: row.Status, Enabled: row.Status,
		UserType:             row.UserType,
		AuthorizedGrantTypes: row.AuthorizedGrantTypes, RedirectURIs: row.RedirectUris,
		Scopes: row.Scopes, AutoApproveScopes: row.AutoApproveScopes, Authorities: row.Authorities,
		AccessTokenValiditySeconds:  row.AccessTokenValiditySeconds,
		RefreshTokenValiditySeconds: row.RefreshTokenValiditySeconds,
		Builtin:                     row.Builtin, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// ListOAuth2Clients returns every configured OAuth2 client with its secret still
// encrypted.
func (r *AuthRepository) ListOAuth2Clients(ctx context.Context) ([]OAuth2Client, error) {
	rows, err := r.queries.ListOAuth2Clients(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]OAuth2Client, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapOAuth2Client(row))
	}
	return items, nil
}

// GetOAuth2ClientByID resolves one client by its primary key.
func (r *AuthRepository) GetOAuth2ClientByID(ctx context.Context, id uint64) (OAuth2Client, error) {
	row, err := r.queries.GetOAuth2ClientByID(ctx, int64(id))
	if err != nil {
		return OAuth2Client{}, err
	}
	return mapOAuth2ClientByID(row), nil
}

// GetOAuth2ClientByClientID resolves one client by its public identifier.
func (r *AuthRepository) GetOAuth2ClientByClientID(ctx context.Context, clientID string) (OAuth2Client, error) {
	row, err := r.queries.GetOAuth2ClientByClientID(ctx, clientID)
	if err != nil {
		return OAuth2Client{}, err
	}
	return mapOAuth2ClientByClientID(row), nil
}

// OAuth2ClientValidity returns the access/refresh lifetimes configured on the
// built-in default client, or sql.ErrNoRows when the client has not been seeded
// yet (the caller falls back to YAML).
func (r *AuthRepository) OAuth2ClientValidity(ctx context.Context, clientID string) (int64, int64, error) {
	row, err := r.queries.GetOAuth2ClientByClientID(ctx, clientID)
	if err != nil {
		return 0, 0, err
	}
	return int64(row.AccessTokenValiditySeconds), int64(row.RefreshTokenValiditySeconds), nil
}

// CreateOAuth2Client inserts a new client and returns its id.
func (r *AuthRepository) CreateOAuth2Client(ctx context.Context, input SaveOAuth2ClientInput) (uint64, error) {
	id, err := r.queries.CreateOAuth2Client(ctx, sqlcstore.CreateOAuth2ClientParams{
		ClientID: input.ClientID, Secret: input.Secret, Logo: input.Logo,
		Description: input.Description, Status: input.Status, UserType: input.UserType,
		AuthorizedGrantTypes: input.AuthorizedGrantTypes, RedirectUris: input.RedirectURIs,
		Scopes: input.Scopes, AutoApproveScopes: input.AutoApproveScopes,
		Authorities:                 input.Authorities,
		AccessTokenValiditySeconds:  input.AccessTokenValiditySeconds,
		RefreshTokenValiditySeconds: input.RefreshTokenValiditySeconds,
		Builtin:                     false,
	})
	return uint64(id), err
}

// UpdateOAuth2Client updates a client's configuration. Builtin status is immutable.
func (r *AuthRepository) UpdateOAuth2Client(ctx context.Context, id uint64, input SaveOAuth2ClientInput) error {
	affected, err := r.queries.UpdateOAuth2Client(ctx, sqlcstore.UpdateOAuth2ClientParams{
		ID: int64(id), Secret: input.Secret, Logo: input.Logo,
		Description: input.Description, UserType: input.UserType,
		AuthorizedGrantTypes: input.AuthorizedGrantTypes, RedirectUris: input.RedirectURIs,
		Scopes: input.Scopes, AutoApproveScopes: input.AutoApproveScopes,
		Authorities:                 input.Authorities,
		AccessTokenValiditySeconds:  input.AccessTokenValiditySeconds,
		RefreshTokenValiditySeconds: input.RefreshTokenValiditySeconds,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateOAuth2ClientStatus toggles a client's status, refusing the built-in one.
func (r *AuthRepository) UpdateOAuth2ClientStatus(ctx context.Context, id uint64, enabled bool) error {
	client, err := r.GetOAuth2ClientByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if client.Builtin {
		return ErrOAuth2ClientProtected
	}
	affected, err := r.queries.UpdateOAuth2ClientStatus(ctx, sqlcstore.UpdateOAuth2ClientStatusParams{
		ID: int64(id), Status: enabled,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteOAuth2Client removes a non-builtin client. Live sessions are checked by
// the HTTP layer before calling this.
func (r *AuthRepository) DeleteOAuth2Client(ctx context.Context, id uint64) error {
	client, err := r.GetOAuth2ClientByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if client.Builtin {
		return ErrOAuth2ClientProtected
	}
	affected, err := r.queries.DeleteOAuth2Client(ctx, int64(id))
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// CountOAuth2ClientTokens counts live refresh rows bound to a client.
func (r *AuthRepository) CountOAuth2ClientTokens(ctx context.Context, clientID string) (int64, error) {
	return r.queries.CountOAuth2ClientTokens(ctx, clientID)
}

// InsertOAuth2Code stores the hash of a one-time authorization code.
func (r *AuthRepository) InsertOAuth2Code(ctx context.Context, codeHash, clientID string, userID uint64, userType, redirectURI, scopes, state string, expiresAt time.Time) error {
	return r.queries.InsertOAuth2Code(ctx, sqlcstore.InsertOAuth2CodeParams{
		Code: codeHash, ClientID: clientID, UserID: userID, UserType: userType,
		RedirectUri: redirectURI, Scopes: scopes, State: state, ExpiresAt: expiresAt,
	})
}

// ConsumeOAuth2Code atomically marks a matching code as consumed. Any mismatch
// (unknown, expired, consumed, client or redirect_uri) yields ErrOAuth2CodeInvalid.
func (r *AuthRepository) ConsumeOAuth2Code(ctx context.Context, codeHash, clientID, redirectURI string) (OAuth2Code, error) {
	row, err := r.queries.ConsumeOAuth2Code(ctx, sqlcstore.ConsumeOAuth2CodeParams{
		Code: codeHash, ClientID: clientID, RedirectUri: redirectURI,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OAuth2Code{}, ErrOAuth2CodeInvalid
		}
		return OAuth2Code{}, err
	}
	return OAuth2Code{UserID: uint64(row.UserID), UserType: row.UserType, Scopes: row.Scopes, State: row.State}, nil
}

// PruneExpiredOAuth2Codes removes codes older than one day past expiration.
func (r *AuthRepository) PruneExpiredOAuth2Codes(ctx context.Context) (int64, error) {
	return r.queries.PruneExpiredOAuth2Codes(ctx)
}

// SaveOAuth2RefreshToken stores a refresh token bound to an OAuth2 client and
// scope set, returning the new session row id embedded as sid in the access JWT.
func (r *AuthRepository) SaveOAuth2RefreshToken(ctx context.Context, userID, tenantID uint64, tokenHash, familyID, clientID, scopes, loginMethod, deviceID, deviceName, ip, userAgent string, expiresAt time.Time) (uint64, error) {
	id, err := r.queries.InsertOAuth2RefreshToken(ctx, sqlcstore.InsertOAuth2RefreshTokenParams{
		UserID: userID, TenantID: optionalUint64Null(tenantID), TokenHash: tokenHash,
		FamilyID: familyID, ClientID: clientID, Scopes: scopes, LoginMethod: loginMethod,
		DeviceID: deviceID, DeviceName: deviceName, Ip: ip, UserAgent: userAgent,
		ExpiresAt: expiresAt,
	})
	return uint64(id), err
}

// FindOAuth2RefreshSession resolves a refresh token together with its client
// and scopes.
func (r *AuthRepository) FindOAuth2RefreshSession(ctx context.Context, tokenHash string) (OAuth2RefreshSession, error) {
	row, err := r.queries.FindOAuth2RefreshSession(ctx, tokenHash)
	if err != nil {
		return OAuth2RefreshSession{}, err
	}
	return OAuth2RefreshSession{
		ID: uint64(row.ID), UserID: row.UserID, TenantID: row.TenantID,
		Username: row.Username, TokenHash: row.TokenHash, FamilyID: row.FamilyID,
		ClientID: row.ClientID, Scopes: row.Scopes, ExpiresAt: row.ExpiresAt,
		RevokedAt: row.RevokedAt,
	}, nil
}

// RotateOAuth2RefreshToken atomically rotates one refresh row while preserving
// its client, scopes and login method. Replayed rows yield ErrTokenReused.
func (r *AuthRepository) RotateOAuth2RefreshToken(ctx context.Context, oldID uint64, userID, tenantID uint64, tokenHash, familyID, clientID, scopes, loginMethod, deviceID, deviceName, ip, userAgent string, expiresAt time.Time) (uint64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	affected, err := q.MarkRefreshTokenRotated(ctx, int64(oldID))
	if err != nil {
		return 0, err
	}
	if affected != 1 {
		return 0, ErrTokenReused
	}
	id, err := q.InsertOAuth2RefreshToken(ctx, sqlcstore.InsertOAuth2RefreshTokenParams{
		UserID: userID, TenantID: optionalUint64Null(tenantID), TokenHash: tokenHash,
		FamilyID: familyID, ClientID: clientID, Scopes: scopes, LoginMethod: loginMethod,
		DeviceID: deviceID, DeviceName: deviceName, Ip: ip, UserAgent: userAgent,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint64(id), nil
}
