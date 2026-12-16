//nolint:testpackage // Testing internal implementation details
package setup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/denisbrodbeck/machineid"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
)

// These tests run in-process: none of them triggers SaveConfiguration
// (which writes to the config path fixed at package init from the real
// home) and none of them sets the pkgmanager instance, so the real
// ~/.boss is untouched. The SaveConfiguration paths live in the child
// binary tests in setup_chunk6_setup_child_test.go.

// encryptLegacy encrypts a value with the legacy AES-CFB scheme that
// migration 7 understands, so the migration tests can feed it values
// that actually decrypt.
func encryptLegacy(t *testing.T, plaintext string) string {
	t.Helper()

	id, err := machineid.ID()
	if err != nil {
		id = "AAAA"
	}
	block, err := aes.NewCipher([]byte(id[:16]))
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	ciphertext := make([]byte, len(plaintext))
	//nolint:staticcheck // Legacy AES-CFB scheme under test; must match oldDecrypt exactly
	stream := cipher.NewCFBEncrypter(block, iv)
	stream.XORKeyStream(ciphertext, []byte(plaintext))
	encoded := make([]byte, 0, aes.BlockSize+len(ciphertext))
	encoded = append(encoded, iv...)
	encoded = append(encoded, ciphertext...)
	return base64.URLEncoding.EncodeToString(encoded)
}

func TestNeedUpdate(t *testing.T) {
	cfg := env.GlobalConfiguration()
	old := cfg.ConfigVersion
	defer func() { cfg.ConfigVersion = old }()

	tests := []struct {
		version int64
		to      int64
		want    bool
	}{
		{version: 0, to: 1, want: true},
		{version: 1, to: 1, want: false},
		{version: 7, to: 1, want: false},
		{version: 6, to: 7, want: true},
	}
	for _, tt := range tests {
		cfg.ConfigVersion = tt.version
		if got := needUpdate(tt.to); got != tt.want {
			t.Errorf("needUpdate(%d) with version %d = %v, want %v", tt.to, tt.version, got, tt.want)
		}
	}
}

func TestExecuteUpdate_AlreadyUpdatedDoesNotRun(t *testing.T) {
	cfg := env.GlobalConfiguration()
	old := cfg.ConfigVersion
	defer func() { cfg.ConfigVersion = old }()

	cfg.ConfigVersion = 7
	ran := false
	executeUpdate(1, func() { ran = true })
	if ran {
		t.Error("executeUpdate(1) with ConfigVersion 7 should not run the update")
	}
	if cfg.ConfigVersion != 7 {
		t.Errorf("ConfigVersion = %d, want 7", cfg.ConfigVersion)
	}
}

func TestOne_SetsInternalRefreshRate(t *testing.T) {
	cfg := env.GlobalConfiguration()
	old := cfg.InternalRefreshRate
	defer func() { cfg.InternalRefreshRate = old }()

	cfg.InternalRefreshRate = 99
	one()
	if cfg.InternalRefreshRate != 5 {
		t.Errorf("InternalRefreshRate = %d, want 5", cfg.InternalRefreshRate)
	}
}

func TestTwo_RenamesOldInternalDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	oldPath := filepath.Join(home, consts.FolderDependencies, consts.BossInternalDirOld+env.HashDelphiPath())
	newPath := filepath.Join(home, consts.FolderDependencies, consts.BossInternalDir+env.HashDelphiPath())
	if err := os.MkdirAll(oldPath, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(oldPath, "keep.txt"), []byte("x"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	two()

	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Errorf("old internal dir should be gone, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(newPath, "keep.txt")); err != nil {
		t.Errorf("renamed file should exist at the new path: %v", err)
	}
}

func TestTwo_MissingOldDirIsSilent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	// No old directory at all: two() must not fail or warn-fatally.
	two()
}

func TestTwo_RenameFailureWarnsButDoesNotFail(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	oldPath := filepath.Join(home, consts.FolderDependencies, consts.BossInternalDirOld+env.HashDelphiPath())
	newPath := filepath.Join(home, consts.FolderDependencies, consts.BossInternalDir+env.HashDelphiPath())
	if err := os.MkdirAll(filepath.Dir(oldPath), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// Old path is a file and the new path already exists as a directory:
	// the rename fails with a non-NotExist error and two() only warns.
	if err := os.WriteFile(oldPath, []byte("x"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.MkdirAll(newPath, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	two()

	if _, err := os.Stat(oldPath); err != nil {
		t.Errorf("failed rename should leave the old file in place: %v", err)
	}
}

func TestSix_RemovesInternalGlobalDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	dir := env.GetInternalGlobalDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "junk.txt"), []byte("x"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	six()

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("internal global dir should be gone, stat err = %v", err)
	}
}

func TestSix_MissingDirIsSilent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	six()
}

func TestMigrateLegacyAuth_NilAuth(t *testing.T) {
	if migrateLegacyAuth("example.com", nil) {
		t.Error("migrateLegacyAuth(nil) should return false")
	}
}

func TestMigrateLegacyAuth_NoLegacyFields(t *testing.T) {
	if migrateLegacyAuth("example.com", &env.Auth{}) {
		t.Error("migrateLegacyAuth with no legacy fields should return false")
	}
}

func TestMigrateLegacyAuth_UndecryptableLegacyIsDropped(t *testing.T) {
	auth := &env.Auth{LegacyUser: "!!!not-base64!!!"}

	if !migrateLegacyAuth("example.com", auth) {
		t.Error("migrateLegacyAuth with a legacy value should return true even when it cannot be decrypted")
	}
	if auth.LegacyUser != "" {
		t.Errorf("LegacyUser = %q, want it cleared", auth.LegacyUser)
	}
	if got := auth.GetUser(); got != "" {
		t.Errorf("GetUser() = %q, want empty (undecryptable value is dropped, not kept)", got)
	}
}

func TestMigrateLegacyAuth_ValidLegacyMigrates(t *testing.T) {
	auth := &env.Auth{
		LegacyUser:       encryptLegacy(t, "alice"),
		LegacyPass:       encryptLegacy(t, "s3cret"),
		LegacyPassPhrase: encryptLegacy(t, "hunter2"),
	}

	if !migrateLegacyAuth("example.com", auth) {
		t.Error("migrateLegacyAuth with legacy values should return true")
	}
	if auth.LegacyUser != "" || auth.LegacyPass != "" || auth.LegacyPassPhrase != "" {
		t.Error("legacy fields should be cleared after migration")
	}
	if got := auth.GetUser(); got != "alice" {
		t.Errorf("GetUser() = %q, want %q", got, "alice")
	}
	if got := auth.GetPassword(); got != "s3cret" {
		t.Errorf("GetPassword() = %q, want %q", got, "s3cret")
	}
	if got := auth.GetPassPhrase(); got != "hunter2" {
		t.Errorf("GetPassPhrase() = %q, want %q", got, "hunter2")
	}
}

func TestMigrateLegacyAuth_EmptyPassphraseIsNotStored(t *testing.T) {
	auth := &env.Auth{LegacyPassPhrase: encryptLegacy(t, "")}

	if !migrateLegacyAuth("example.com", auth) {
		t.Error("migrateLegacyAuth with a legacy passphrase should return true")
	}
	if auth.PassPhrase != "" {
		t.Errorf("PassPhrase = %q, want empty (an empty passphrase means the key has none)", auth.PassPhrase)
	}
	if auth.LegacyPassPhrase != "" {
		t.Errorf("LegacyPassPhrase = %q, want it cleared", auth.LegacyPassPhrase)
	}
}

func TestDecryptLegacy_EmptyValue(t *testing.T) {
	if _, ok := decryptLegacy("example.com", "user", ""); ok {
		t.Error("decryptLegacy(\"\") should return false")
	}
}

func TestDecryptLegacy_InvalidBase64(t *testing.T) {
	if _, ok := decryptLegacy("example.com", "user", "!!!not-base64!!!"); ok {
		t.Error("decryptLegacy with invalid base64 should return false")
	}
}

func TestDecryptLegacy_ValidValue(t *testing.T) {
	decrypted, ok := decryptLegacy("example.com", "user", encryptLegacy(t, "bob"))
	if !ok {
		t.Fatal("decryptLegacy with a valid legacy value should return true")
	}
	if decrypted != "bob" {
		t.Errorf("decrypted = %q, want %q", decrypted, "bob")
	}
}

func TestOldDecrypt_NonStringInput(t *testing.T) {
	if _, err := oldDecrypt(42); err == nil {
		t.Error("oldDecrypt(42) should return an error")
	}
}

func TestOldDecrypt_InvalidBase64(t *testing.T) {
	if _, err := oldDecrypt("!!!not-base64!!!"); err == nil {
		t.Error("oldDecrypt with invalid base64 should return an error")
	}
}

func TestOldDecrypt_ShortCiphertext(t *testing.T) {
	// Valid base64, but shorter than one AES block.
	short := base64.URLEncoding.EncodeToString([]byte("tiny"))
	if _, err := oldDecrypt(short); err == nil {
		t.Error("oldDecrypt with a too-short ciphertext should return an error")
	}
}

func TestOldDecrypt_RoundTrip(t *testing.T) {
	decrypted, err := oldDecrypt(encryptLegacy(t, "legacy-secret"))
	if err != nil {
		t.Fatalf("oldDecrypt: %v", err)
	}
	if decrypted != "legacy-secret" {
		t.Errorf("decrypted = %q, want %q", decrypted, "legacy-secret")
	}
}

func TestSeven_NoLegacyFieldsDoesNothing(t *testing.T) {
	cfg := env.GlobalConfiguration()
	oldAuth := cfg.Auth
	defer func() { cfg.Auth = oldAuth }()

	cfg.Auth = map[string]*env.Auth{
		"example.com": {User: "plain"},
		"other.com":   nil,
	}

	seven()

	if got := cfg.Auth["example.com"].User; got != "plain" {
		t.Errorf("Auth user = %q, want unchanged %q", got, "plain")
	}
}

func TestCleanup_ModulesDirAbsentReturnsEarly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	cfg := env.GlobalConfiguration()
	oldUpdate := cfg.LastInternalUpdate
	oldInternal := env.GetInternal()
	oldFlag := internalModulesReinstalled
	defer func() {
		cfg.LastInternalUpdate = oldUpdate
		env.SetInternal(oldInternal)
		internalModulesReinstalled = oldFlag
	}()
	internalModulesReinstalled = false

	cleanup()

	if !cfg.LastInternalUpdate.Before(time.Now().AddDate(-999, 0, 0)) {
		t.Errorf("LastInternalUpdate = %v, want ~1000 years in the past", cfg.LastInternalUpdate)
	}
	if env.GetInternal() {
		t.Error("cleanup with no modules dir should leave the internal flag false")
	}
}

func TestCleanup_AlreadyReinstalledReturnsImmediately(t *testing.T) {
	oldInternal := env.GetInternal()
	oldFlag := internalModulesReinstalled
	defer func() {
		env.SetInternal(oldInternal)
		internalModulesReinstalled = oldFlag
	}()
	internalModulesReinstalled = true

	cleanup()

	if !env.GetInternal() {
		t.Error("cleanup after a previous cleanup in this run should restore the internal flag")
	}
}

func TestCleanup_ModulesDirPresentWithoutInstanceRemovesLock(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	cfg := env.GlobalConfiguration()
	oldUpdate := cfg.LastInternalUpdate
	oldInternal := env.GetInternal()
	oldFlag := internalModulesReinstalled
	defer func() {
		cfg.LastInternalUpdate = oldUpdate
		env.SetInternal(oldInternal)
		internalModulesReinstalled = oldFlag
	}()
	internalModulesReinstalled = false

	modulesDir := filepath.Join(home, consts.FolderDependencies, env.HashDelphiPath())
	if err := os.MkdirAll(modulesDir, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	lockPath := filepath.Join(modulesDir, consts.FilePackageLock)
	if err := os.WriteFile(lockPath, []byte("{}"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// No pkgmanager instance is set in this process, so LoadPackage fails
	// and cleanup returns before the install step.
	cleanup()

	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Errorf("lock file should have been removed, stat err = %v", err)
	}
	if _, err := os.Stat(modulesDir); err != nil {
		t.Errorf("modules dir itself should be left alone: %v", err)
	}
}

func TestCleanup_LockRemoveErrorIsIgnored(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)

	cfg := env.GlobalConfiguration()
	oldUpdate := cfg.LastInternalUpdate
	oldInternal := env.GetInternal()
	oldFlag := internalModulesReinstalled
	defer func() {
		cfg.LastInternalUpdate = oldUpdate
		env.SetInternal(oldInternal)
		internalModulesReinstalled = oldFlag
	}()
	internalModulesReinstalled = false

	modulesDir := filepath.Join(home, consts.FolderDependencies, env.HashDelphiPath())
	// The lock path is a non-empty directory: os.Remove fails with a
	// non-NotExist error and cleanup only logs it.
	lockPath := filepath.Join(modulesDir, consts.FilePackageLock)
	if err := os.MkdirAll(lockPath, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(lockPath, "x"), []byte("x"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// No pkgmanager instance is set in this process, so LoadPackage fails
	// and cleanup returns before the install step.
	cleanup()

	if _, err := os.Stat(lockPath); err != nil {
		t.Errorf("failed lock removal should leave the lock in place: %v", err)
	}
}

func TestInitializePath_AlreadyAdvisedReturnsImmediately(t *testing.T) {
	cfg := env.GlobalConfiguration()
	old := cfg.Advices.SetupPath
	defer func() { cfg.Advices.SetupPath = old }()
	cfg.Advices.SetupPath = true

	before := os.Getenv("PATH")
	InitializePath()
	if got := os.Getenv("PATH"); got != before {
		t.Error("InitializePath with SetupPath already advised should not touch PATH")
	}
}

func TestInitializePath_NonTTYAddsPaths(t *testing.T) {
	cfg := env.GlobalConfiguration()
	old := cfg.Advices.SetupPath
	defer func() { cfg.Advices.SetupPath = old }()
	cfg.Advices.SetupPath = false

	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)
	t.Setenv("PATH", os.Getenv("PATH"))
	t.Chdir(t.TempDir())

	InitializePath()

	// Stdout is not a TTY in tests, so the spinner/sleep branch is skipped
	// and the advice is not marked as done — but the paths are added.
	if got := os.Getenv("PATH"); !strings.Contains(got, env.GetGlobalBinPath()) {
		t.Errorf("PATH should contain the global bin path %q", env.GetGlobalBinPath())
	}
	if cfg.Advices.SetupPath {
		t.Error("Advices.SetupPath should stay false when stdout is not a TTY")
	}
}

func TestInitializeDelphiVersion_ValidStoredPathIsKept(t *testing.T) {
	cfg := env.GlobalConfiguration()
	old := cfg.DelphiPath
	defer func() { cfg.DelphiPath = old }()

	dir := t.TempDir()
	cfg.DelphiPath = dir

	initializeDelphiVersion()

	if cfg.DelphiPath != dir {
		t.Errorf("DelphiPath = %q, want the valid stored path kept", cfg.DelphiPath)
	}
}

func TestInitializeDelphiVersion_NoDelphiOnLinux(t *testing.T) {
	cfg := env.GlobalConfiguration()
	old := cfg.DelphiPath
	defer func() { cfg.DelphiPath = old }()

	cfg.DelphiPath = ""

	// On Linux `where dcc32` does not exist and the registry stub is empty,
	// so detection finds nothing and the path stays empty.
	initializeDelphiVersion()

	if cfg.DelphiPath != "" {
		t.Errorf("DelphiPath = %q, want empty (no Delphi on Linux)", cfg.DelphiPath)
	}
}
