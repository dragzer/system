package app

import (
	"database/sql"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"dragz-admin/server/internal/config"
	"dragz-admin/server/internal/store"
)

type fakeBootstrapRepo struct {
	users   int64
	admin   store.BootstrapAdmin
	findErr error

	createdUsername string
	createdHash     string

	rotateCalls  int
	rotatedID    uint64
	rotatedOld   string
	rotatedNew   string
	rotateResult bool

	clearCalls int
}

func (f *fakeBootstrapRepo) CountUsers() (int64, error) { return f.users, nil }

func (f *fakeBootstrapRepo) CreateBootstrapAdmin(username, passwordHash string) error {
	f.createdUsername = username
	f.createdHash = passwordHash
	return nil
}

func (f *fakeBootstrapRepo) FindBootstrapAdmin(string) (store.BootstrapAdmin, error) {
	if f.findErr != nil {
		return store.BootstrapAdmin{}, f.findErr
	}
	return f.admin, nil
}

func (f *fakeBootstrapRepo) RotateBootstrapAdminPassword(userID uint64, oldHash, newHash string) (bool, error) {
	f.rotateCalls++
	f.rotatedID = userID
	f.rotatedOld = oldHash
	f.rotatedNew = newHash
	return f.rotateResult, nil
}

func (f *fakeBootstrapRepo) ClearBootstrapPasswordChange(string) error {
	f.clearCalls++
	return nil
}

func mustHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	return string(hash)
}

func TestEnsureBootstrapAdminCreatesAdminOnEmptyDatabase(t *testing.T) {
	repo := &fakeBootstrapRepo{users: 0}
	if err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin", AdminPassword: "ConfiguredPass123!"}, false); err != nil {
		t.Fatalf("ensureBootstrapAdmin: %v", err)
	}
	if repo.createdUsername != "admin" {
		t.Fatalf("created username = %q", repo.createdUsername)
	}
	if bcrypt.CompareHashAndPassword([]byte(repo.createdHash), []byte("ConfiguredPass123!")) != nil {
		t.Fatal("created hash does not match configured password")
	}
	if bcrypt.CompareHashAndPassword([]byte(repo.createdHash), []byte(LegacyDefaultBootstrapPassword)) == nil {
		t.Fatal("created hash must not match the public default password")
	}
	if repo.rotateCalls != 0 {
		t.Fatalf("unexpected rotation calls: %d", repo.rotateCalls)
	}
}

func TestEnsureBootstrapAdminRequiresPasswordOnEmptyDatabase(t *testing.T) {
	repo := &fakeBootstrapRepo{users: 0}
	err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin"}, false)
	if err == nil || !strings.Contains(err.Error(), "Bootstrap.AdminPassword is required") {
		t.Fatalf("expected missing password error, got %v", err)
	}
	if repo.createdHash != "" {
		t.Fatal("must not create an admin without a password")
	}
}

func TestEnsureBootstrapAdminRotatesPublicDefaultPassword(t *testing.T) {
	oldHash := mustHash(t, LegacyDefaultBootstrapPassword)
	repo := &fakeBootstrapRepo{
		users:        3,
		admin:        store.BootstrapAdmin{ID: 1, Username: "admin", PasswordHash: oldHash, TokenVersion: 7},
		rotateResult: true,
	}
	if err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin", AdminPassword: "RotatedPass123!"}, false); err != nil {
		t.Fatalf("ensureBootstrapAdmin: %v", err)
	}
	if repo.rotateCalls != 1 || repo.rotatedID != 1 || repo.rotatedOld != oldHash {
		t.Fatalf("rotation = calls %d id %d old %q", repo.rotateCalls, repo.rotatedID, repo.rotatedOld)
	}
	if bcrypt.CompareHashAndPassword([]byte(repo.rotatedNew), []byte("RotatedPass123!")) != nil {
		t.Fatal("new hash does not match configured password")
	}
	if bcrypt.CompareHashAndPassword([]byte(repo.rotatedNew), []byte(LegacyDefaultBootstrapPassword)) == nil {
		t.Fatal("rotated hash must not still match the public default")
	}
}

func TestEnsureBootstrapAdminRefusesDefaultWithoutReplacement(t *testing.T) {
	oldHash := mustHash(t, LegacyDefaultBootstrapPassword)
	for _, password := range []string{"", LegacyDefaultBootstrapPassword, devDefaultBootstrapPassword} {
		repo := &fakeBootstrapRepo{
			users: 3,
			admin: store.BootstrapAdmin{ID: 1, Username: "admin", PasswordHash: oldHash},
		}
		err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin", AdminPassword: password}, false)
		if err == nil {
			t.Fatalf("password %q: expected startup refusal", password)
		}
		if repo.rotateCalls != 0 {
			t.Fatalf("password %q: must not rotate to an unusable replacement", password)
		}
	}
}

func TestEnsureBootstrapAdminNeverOverwritesChangedPassword(t *testing.T) {
	userHash := mustHash(t, "UserChosenPass123!")
	repo := &fakeBootstrapRepo{
		users: 3,
		admin: store.BootstrapAdmin{ID: 1, Username: "admin", PasswordHash: userHash},
	}
	if err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin", AdminPassword: "AnotherPass123!"}, false); err != nil {
		t.Fatalf("ensureBootstrapAdmin: %v", err)
	}
	if repo.rotateCalls != 0 {
		t.Fatal("a password the user already changed must never be overwritten")
	}
}

func TestEnsureBootstrapAdminSkipsMissingBootstrapAccount(t *testing.T) {
	repo := &fakeBootstrapRepo{users: 3, findErr: sql.ErrNoRows}
	if err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin", AdminPassword: "AnotherPass123!"}, false); err != nil {
		t.Fatalf("ensureBootstrapAdmin: %v", err)
	}
	if repo.rotateCalls != 0 {
		t.Fatal("missing bootstrap account must be a no-op")
	}
}

func TestEnsureBootstrapAdminSecondReplicaNoOpAfterRotation(t *testing.T) {
	oldHash := mustHash(t, LegacyDefaultBootstrapPassword)
	first := &fakeBootstrapRepo{
		users:        3,
		admin:        store.BootstrapAdmin{ID: 1, Username: "admin", PasswordHash: oldHash},
		rotateResult: true,
	}
	cfg := config.BootstrapConf{AdminUsername: "admin", AdminPassword: "RotatedPass123!"}
	if err := ensureBootstrapAdmin(first, cfg, false); err != nil {
		t.Fatalf("first replica: %v", err)
	}
	// The second replica re-reads the row and sees the new hash: its CAS would
	// affect zero rows and it must not even attempt a second rotation.
	second := &fakeBootstrapRepo{
		users:        3,
		admin:        store.BootstrapAdmin{ID: 1, Username: "admin", PasswordHash: first.rotatedNew},
		rotateResult: false,
	}
	if err := ensureBootstrapAdmin(second, cfg, false); err != nil {
		t.Fatalf("second replica: %v", err)
	}
	if second.rotateCalls != 0 {
		t.Fatalf("second replica attempted %d rotations", second.rotateCalls)
	}
}

func TestEnsureBootstrapAdminDevKeepsDefaultPasswordWithoutForcedChange(t *testing.T) {
	oldHash := mustHash(t, LegacyDefaultBootstrapPassword)
	repo := &fakeBootstrapRepo{
		users: 3,
		admin: store.BootstrapAdmin{ID: 1, Username: "admin", PasswordHash: oldHash},
	}
	if err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin", AdminPassword: "Dragz123"}, true); err != nil {
		t.Fatalf("ensureBootstrapAdmin: %v", err)
	}
	if repo.rotateCalls != 0 {
		t.Fatalf("development mode must not rotate the default password, got %d calls", repo.rotateCalls)
	}
	if repo.clearCalls != 1 {
		t.Fatalf("development mode must clear must_change_password once, got %d calls", repo.clearCalls)
	}
}

func TestEnsureBootstrapAdminDevEmptyDatabaseClearsForcedChange(t *testing.T) {
	repo := &fakeBootstrapRepo{users: 0}
	if err := ensureBootstrapAdmin(repo, config.BootstrapConf{AdminUsername: "admin", AdminPassword: "Dragz123"}, true); err != nil {
		t.Fatalf("ensureBootstrapAdmin: %v", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(repo.createdHash), []byte(LegacyDefaultBootstrapPassword)) != nil {
		t.Fatal("created hash does not match configured development password")
	}
	if repo.clearCalls != 1 {
		t.Fatalf("development mode must clear must_change_password once, got %d calls", repo.clearCalls)
	}
}
