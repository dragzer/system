package store

import (
	"context"

	"dragz-admin/server/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/server/internal/store/sqlc"
)

// BootstrapAdmin is the minimal projection of the bootstrap administrator row
// used by the startup password-rotation check.
type BootstrapAdmin struct {
	ID           uint64
	Username     string
	PasswordHash string
	TokenVersion uint64
}

// FindBootstrapAdmin loads the account the configured bootstrap username
// points at. A missing row surfaces as sql.ErrNoRows.
func (r *AuthRepository) FindBootstrapAdmin(username string) (BootstrapAdmin, error) {
	ctx := ctxkey.WithRLSBypass(context.Background(), true)
	row, err := r.queries.GetBootstrapAdmin(ctx, username)
	if err != nil {
		return BootstrapAdmin{}, err
	}
	return BootstrapAdmin{
		ID:           uint64(row.ID),
		Username:     row.Username,
		PasswordHash: row.PasswordHash,
		TokenVersion: row.TokenVersion,
	}, nil
}

// RotateBootstrapAdminPassword replaces the stored hash only while it still
// equals oldHash (compare-and-swap), forces a password change on the next login
// and bumps token_version to revoke every session issued under the old
// password. It reports whether this call performed the rotation; false means
// another replica or the user already changed the password.
func (r *AuthRepository) RotateBootstrapAdminPassword(userID uint64, oldHash, newHash string) (bool, error) {
	ctx := ctxkey.WithRLSBypass(context.Background(), true)
	affected, err := r.queries.RotateBootstrapAdminPassword(ctx, sqlcstore.RotateBootstrapAdminPasswordParams{
		PasswordHash:   newHash,
		ID:             int64(userID),
		PasswordHash_2: oldHash,
	})
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// ClearBootstrapPasswordChange clears must_change_password for the named
// bootstrap administrator. Used only when AllowDevSecrets is enabled so local
// development can log in with the documented default password directly.
func (r *AuthRepository) ClearBootstrapPasswordChange(username string) error {
	ctx := ctxkey.WithRLSBypass(context.Background(), true)
	_, err := r.db.ExecContext(ctx,
		`UPDATE sys_user SET must_change_password = FALSE WHERE lower(username) = lower($1) AND deleted_at IS NULL`,
		username)
	return err
}
