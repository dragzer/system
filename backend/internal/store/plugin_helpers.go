package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/sqlc-dev/pqtype"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// This file is the public persistence bridge for compiled-in plugins.
//
// Plugins own their own tables through their own sqlc package, but a few core
// tables (social identities, tenants, config) stay core-owned. These helpers
// are the supported way for a plugin to read or write them: they take an
// explicit user_type so admin and member rows never mix, and every query runs
// through DBTX(ctx, db) so a request transaction and its RLS session variables
// apply exactly as they do for core repositories.

// SocialProviderAuth is the login-relevant slice of one sys_social_provider
// row, scoped to a user_type ('admin' or 'member').
type SocialProviderAuth struct {
	ID                    uint64
	ProviderType          string
	Name                  string
	ClientID              string
	ClientSecretEncrypted string
	CallbackURL           string
}

// SocialIdentity is one sys_social_user row with its provider display fields.
type SocialIdentity struct {
	ID               uint64
	UserID           uint64
	ProviderID       uint64
	ProviderType     string
	ProviderName     string
	ExternalUserID   string
	ExternalUsername string
	ExternalEmail    string
	UnionID          string
	AvatarURL        string
	BoundAt          time.Time
	LastLoginAt      sql.NullTime
}

// SocialIdentityInput is the payload for CreateSocialIdentity.
type SocialIdentityInput struct {
	UserType         string
	UserID           uint64
	ProviderID       uint64
	ExternalUserID   string
	ExternalUsername string
	ExternalEmail    string
	UnionID          string
	AvatarURL        string
	ProfileJSON      []byte
}

// TenantBrief is the lookup-only view of one sys_tenant row.
type TenantBrief struct {
	ID      uint64
	Code    string
	Name    string
	Enabled bool
	Live    bool
}

func (r *SocialIdentity) scan(row interface{ Scan(...any) error }) error {
	var lastLogin sql.NullTime
	if err := row.Scan(
		&r.ID, &r.UserID, &r.ProviderID, &r.ProviderType, &r.ProviderName,
		&r.ExternalUserID, &r.ExternalUsername, &r.ExternalEmail, &r.UnionID, &r.AvatarURL,
		&r.BoundAt, &lastLogin,
	); err != nil {
		return err
	}
	r.LastLoginAt = lastLogin
	return nil
}

// SocialProviderByID loads an enabled, live social provider of userType.
func SocialProviderByID(ctx context.Context, db *DB, providerID uint64, userType string) (SocialProviderAuth, error) {
	var out SocialProviderAuth
	if db == nil {
		return out, sql.ErrConnDone
	}
	err := DBTX(ctx, db).QueryRowContext(ctx, sqlQuery("SocialProviderAuthByID"), providerID, userType).Scan(
		&out.ID, &out.ProviderType, &out.Name, &out.ClientID, &out.ClientSecretEncrypted, &out.CallbackURL,
	)
	return out, err
}

// SocialIdentityUserByExternal resolves the account bound to one external id.
func SocialIdentityUserByExternal(ctx context.Context, db *DB, providerID uint64, externalUserID, userType string) (uint64, error) {
	var userID uint64
	if db == nil {
		return 0, sql.ErrConnDone
	}
	err := DBTX(ctx, db).QueryRowContext(ctx, sqlQuery("SocialIdentityUserByExternal"), providerID, externalUserID, userType).Scan(&userID)
	return userID, err
}

// SocialIdentityUserByUnion resolves an account by union id within one provider type.
func SocialIdentityUserByUnion(ctx context.Context, db *DB, providerType, unionID, userType string) (uint64, error) {
	var userID uint64
	if db == nil {
		return 0, sql.ErrConnDone
	}
	err := DBTX(ctx, db).QueryRowContext(ctx, sqlQuery("SocialIdentityUserByUnion"), providerType, unionID, userType).Scan(&userID)
	return userID, err
}

// SocialIdentityByID loads one binding of userType.
func SocialIdentityByID(ctx context.Context, db *DB, identityID uint64, userType string) (SocialIdentity, error) {
	var out SocialIdentity
	if db == nil {
		return out, sql.ErrConnDone
	}
	err := DBTX(ctx, db).QueryRowContext(ctx, sqlQuery("SocialIdentityByID"), identityID, userType).Scan(
		&out.ID, &out.UserID, &out.ProviderID, &out.UnionID, &out.ExternalUserID,
		&out.ExternalUsername, &out.ExternalEmail,
	)
	return out, err
}

// ListSocialIdentities returns every binding of one account of userType.
func ListSocialIdentities(ctx context.Context, db *DB, userType string, userID uint64) ([]SocialIdentity, error) {
	if db == nil {
		return nil, sql.ErrConnDone
	}
	rows, err := DBTX(ctx, db).QueryContext(ctx, sqlQuery("SocialIdentitiesByUser"), userID, userType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SocialIdentity, 0)
	for rows.Next() {
		var item SocialIdentity
		if err := item.scan(rows); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListSocialIdentitiesForUsers returns the bindings of several accounts of
// userType grouped by account id. Accounts without bindings are absent.
func ListSocialIdentitiesForUsers(ctx context.Context, db *DB, userType string, userIDs []uint64) (map[uint64][]SocialIdentity, error) {
	out := make(map[uint64][]SocialIdentity, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	if db == nil {
		return nil, sql.ErrConnDone
	}
	rows, err := DBTX(ctx, db).QueryContext(ctx, sqlQuery("SocialIdentitiesByUsers"), userType, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item SocialIdentity
		if err := item.scan(rows); err != nil {
			return nil, err
		}
		out[item.UserID] = append(out[item.UserID], item)
	}
	return out, rows.Err()
}

// SocialProviderTypesForUsers returns the distinct provider types each account
// is bound to, ordered by provider type. Accounts without bindings are absent.
func SocialProviderTypesForUsers(ctx context.Context, db *DB, userType string, userIDs []uint64) (map[uint64][]string, error) {
	out := make(map[uint64][]string, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	if db == nil {
		return nil, sql.ErrConnDone
	}
	rows, err := DBTX(ctx, db).QueryContext(ctx, sqlQuery("SocialProviderTypesByUsers"), userType, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			userID       uint64
			providerType string
		)
		if err := rows.Scan(&userID, &providerType); err != nil {
			return nil, err
		}
		out[userID] = append(out[userID], providerType)
	}
	return out, rows.Err()
}

// CreateSocialIdentity inserts one binding of userType.
func CreateSocialIdentity(ctx context.Context, db *DB, in SocialIdentityInput) error {
	if db == nil {
		return sql.ErrConnDone
	}
	profile := pqtype.NullRawMessage{}
	if len(in.ProfileJSON) > 0 {
		profile = pqtype.NullRawMessage{RawMessage: in.ProfileJSON, Valid: true}
	}
	_, err := DBTX(ctx, db).ExecContext(ctx, sqlQuery("CreateSocialIdentity"),
		in.UserType, in.UserID, in.ProviderID, in.ExternalUserID, in.ExternalUsername,
		in.ExternalEmail, in.UnionID, in.AvatarURL, profile,
	)
	return err
}

// CountSocialIdentities counts the bindings of one account of userType.
func CountSocialIdentities(ctx context.Context, db *DB, userType string, userID uint64) (int64, error) {
	var count int64
	if db == nil {
		return 0, sql.ErrConnDone
	}
	err := DBTX(ctx, db).QueryRowContext(ctx, sqlQuery("CountSocialIdentities"), userID, userType).Scan(&count)
	return count, err
}

// DeleteSocialIdentity removes one binding of userType and reports the rows affected.
func DeleteSocialIdentity(ctx context.Context, db *DB, identityID uint64, userType string) (int64, error) {
	if db == nil {
		return 0, sql.ErrConnDone
	}
	result, err := DBTX(ctx, db).ExecContext(ctx, sqlQuery("DeleteSocialIdentity"), identityID, userType)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// DeleteSocialIdentitiesByUser removes every binding of one account of userType.
func DeleteSocialIdentitiesByUser(ctx context.Context, db *DB, userType string, userID uint64) error {
	if db == nil {
		return sql.ErrConnDone
	}
	_, err := DBTX(ctx, db).ExecContext(ctx, sqlQuery("DeleteSocialIdentitiesByUser"), userID, userType)
	return err
}

// SocialBoundUserIDs returns every user of userType that has at least one
// social binding. The result is never nil (an empty slice means "none"), so a
// caller can use it as an exact set filter.
func SocialBoundUserIDs(ctx context.Context, db *DB, userType string) ([]uint64, error) {
	return queryUserIDs(ctx, db, "SocialBoundUserIDs", userType)
}

// SocialProviderUserIDs returns every user of userType bound to providerType.
func SocialProviderUserIDs(ctx context.Context, db *DB, userType, providerType string) ([]uint64, error) {
	return queryUserIDs(ctx, db, "SocialProviderUserIDs", userType, providerType)
}

func queryUserIDs(ctx context.Context, db *DB, name string, args ...any) ([]uint64, error) {
	if db == nil {
		return nil, sql.ErrConnDone
	}
	rows, err := DBTX(ctx, db).QueryContext(ctx, sqlQuery(name), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]uint64, 0)
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// TenantBriefs returns the brief view of the requested tenants, keyed by id.
// Missing ids are absent from the map (callers treat them as soft-deleted).
func TenantBriefs(ctx context.Context, db *DB, ids []uint64) (map[uint64]TenantBrief, error) {
	out := make(map[uint64]TenantBrief, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	if db == nil {
		return nil, sql.ErrConnDone
	}
	rows, err := DBTX(ctx, db).QueryContext(ctx, sqlQuery("TenantBriefsByIDs"), pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item TenantBrief
		if err := rows.Scan(&item.ID, &item.Code, &item.Name, &item.Enabled, &item.Live); err != nil {
			return nil, err
		}
		out[item.ID] = item
	}
	return out, rows.Err()
}

// EffectiveConfigIntValue reads an integer config key for the request tenant
// (tenant override merged into the platform value). A missing key resolves to
// 0 so callers can treat it as "unset".
func EffectiveConfigIntValue(ctx context.Context, db *DB, key string) (int, error) {
	if db == nil {
		return 0, sql.ErrConnDone
	}
	value, err := sqlcstore.New(DBTX(ctx, db)).GetEffectiveConfigValue(ctx, sqlcstore.GetEffectiveConfigValueParams{
		ConfigKey: key, TenantID: requestTenantID(ctx),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, err
	}
	return parsed, nil
}
