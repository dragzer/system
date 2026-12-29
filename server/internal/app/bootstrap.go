package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/crypto/bcrypt"

	"dragz-admin/server/internal/config"
	"dragz-admin/server/internal/store"
)

// LegacyDefaultBootstrapPassword is the bcrypt hash shipped for the seeded
// administrator in migrations/001_system_init.sql. It is public knowledge and
// must never remain usable after startup.
const LegacyDefaultBootstrapPassword = "Dragz123"

// devDefaultBootstrapPassword is the old config default rejected in production.
const devDefaultBootstrapPassword = "Admin12345!"

// EnsureBootstrapAdmin reconciles the initial administrator with the configured
// Bootstrap credentials. It must run after core migrations have created
// sys_user, while the startup migration lock is held: that serialises the
// check-and-rotate across replicas.
//
// Rules:
//   - Development mode (AllowDevSecrets=true): the public default "Dragz123"
//     stays usable and must_change_password is cleared, so local developers can
//     log in without being forced to change the password first. An empty
//     database still creates the administrator from Bootstrap (password required).
//   - Production mode (AllowDevSecrets=false): an existing administrator still
//     on "Dragz123" is rotated to a non-default Bootstrap.AdminPassword, forced
//     to change its password and has token_version bumped to revoke sessions;
//     without a usable configured password the process refuses to start.
//   - In both modes, an existing administrator whose hash no longer matches the
//     public default is never touched, even if Bootstrap.AdminPassword changed.
func (c *Context) EnsureBootstrapAdmin(ctx context.Context) error {
	schemaDB := c.SchemaDB
	if schemaDB == nil {
		schemaDB = c.DB
	}
	if schemaDB == nil {
		return errors.New("bootstrap administrator: no database handle")
	}
	return ensureBootstrapAdmin(store.NewAuthRepository(schemaDB), c.bootstrap, c.AllowDevSecrets)
}

// bootstrapAdminRepo is the slice of *store.AuthRepository used by the
// startup reconciliation; a narrow interface keeps the decision logic testable.
type bootstrapAdminRepo interface {
	CountUsers() (int64, error)
	CreateBootstrapAdmin(username, passwordHash string) error
	FindBootstrapAdmin(username string) (store.BootstrapAdmin, error)
	RotateBootstrapAdminPassword(userID uint64, oldHash, newHash string) (bool, error)
	ClearBootstrapPasswordChange(username string) error
}

func ensureBootstrapAdmin(repo bootstrapAdminRepo, cfg config.BootstrapConf, allowDevSecrets bool) error {
	username := strings.TrimSpace(cfg.AdminUsername)
	if username == "" {
		username = "admin"
	}

	count, err := repo.CountUsers()
	if err != nil {
		return fmt.Errorf("count bootstrap users: %w", err)
	}
	if count == 0 {
		password := cfg.AdminPassword
		if password == "" {
			return errors.New("bootstrap administrator: Bootstrap.AdminPassword is required for an empty database")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return fmt.Errorf("hash bootstrap password: %w", err)
		}
		if err := repo.CreateBootstrapAdmin(username, string(hash)); err != nil {
			return fmt.Errorf("create bootstrap admin: %w", err)
		}
		if allowDevSecrets {
			if err := repo.ClearBootstrapPasswordChange(username); err != nil {
				return fmt.Errorf("clear bootstrap password change flag: %w", err)
			}
			logx.Infof("created bootstrap administrator %q in development mode; password change is not forced", username)
			return nil
		}
		logx.Infof("created bootstrap administrator %q; it must change its password on first login", username)
		return nil
	}

	admin, err := repo.FindBootstrapAdmin(username)
	if errors.Is(err, sql.ErrNoRows) {
		// The bootstrap account was renamed or removed. Nothing to reconcile.
		return nil
	}
	if err != nil {
		return fmt.Errorf("load bootstrap admin: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(LegacyDefaultBootstrapPassword)) != nil {
		// The account already moved off the public default. Never overwrite a
		// password the user chose.
		return nil
	}
	if allowDevSecrets {
		if err := repo.ClearBootstrapPasswordChange(username); err != nil {
			return fmt.Errorf("clear bootstrap password change flag: %w", err)
		}
		logx.Infof("development mode: bootstrap administrator %q keeps the default password; password change not required", username)
		return nil
	}

	password := cfg.AdminPassword
	if !usableReplacementPassword(password) {
		return fmt.Errorf("bootstrap administrator %q still uses the public default password %q; "+
			"set Bootstrap.AdminPassword to a strong non-default value (or run the documented password reset flow) and restart",
			username, LegacyDefaultBootstrapPassword)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash bootstrap password: %w", err)
	}
	rotated, err := repo.RotateBootstrapAdminPassword(admin.ID, admin.PasswordHash, string(hash))
	if err != nil {
		return fmt.Errorf("rotate bootstrap admin password: %w", err)
	}
	if rotated {
		logx.Infof("rotated bootstrap administrator %q off the public default password; sessions revoked and password change required", username)
	}
	return nil
}

// usableReplacementPassword rejects the public defaults and empty values. Full
// production strength rules live in config.ValidateBootstrapAdmin.
func usableReplacementPassword(password string) bool {
	if password == "" {
		return false
	}
	return password != LegacyDefaultBootstrapPassword && password != devDefaultBootstrapPassword
}
