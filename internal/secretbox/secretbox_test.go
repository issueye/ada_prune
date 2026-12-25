package secretbox

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	box, err := FromKey(make([]byte, KeySize))
	if err != nil {
		t.Fatalf("FromKey: %v", err)
	}
	const secret = "user_0123456789abcdef0123456789abcdef"
	sealed, err := box.Encrypt(secret, "credential:1:a")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if strings.Contains(sealed, secret) {
		t.Fatal("ciphertext contains the plaintext")
	}
	plain, err := box.Decrypt(sealed, "credential:1:a")
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if plain != secret {
		t.Fatalf("round trip mismatch: %q", plain)
	}
}

func TestEncryptUsesFreshNonce(t *testing.T) {
	box, _ := FromKey(make([]byte, KeySize))
	a, _ := box.Encrypt("same", "x")
	b, _ := box.Encrypt("same", "x")
	if a == b {
		t.Fatal("two encryptions of the same plaintext produced identical ciphertext")
	}
}

func TestDecryptRejectsTamperedCiphertext(t *testing.T) {
	box, _ := FromKey(make([]byte, KeySize))
	sealed, _ := box.Encrypt("secret", "x")
	// Tamper a middle byte of the payload: decode, flip, re-encode. Flipping
	// the last base64 character is not reliable — the decoder ignores the
	// final character's non-zero padding bits, and a one-in-four chance of
	// those bits carrying the whole change made this test flaky.
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealed, "v2."))
	if err != nil {
		t.Fatalf("decode sealed: %v", err)
	}
	raw[len(raw)/2] ^= 0x40
	if _, err := box.Decrypt("v2."+base64.RawStdEncoding.EncodeToString(raw), "x"); err == nil {
		t.Fatal("tampered ciphertext decrypted without error")
	}
}

func TestFromKeyRejectsWrongLength(t *testing.T) {
	if _, err := FromKey(make([]byte, 16)); err == nil {
		t.Fatal("accepted a 16-byte key")
	}
}

func TestMask(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"abc", "…"},
		{"abcdef", "abcd…"},
		{"user_abcd1234wxyz", "user_abc…wxyz"},
		{"user_0123456789abcdef0123456789abcdef", "user_012…cdef"},
	}
	for _, c := range cases {
		if got := Mask(c.in); got != c.want {
			t.Errorf("Mask(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMaskNeverRevealsShortSecrets(t *testing.T) {
	const secret = "abc"
	if got := Mask(secret); strings.Contains(got, secret) {
		t.Fatalf("Mask(%q) = %q leaks the secret", secret, got)
	}
}

func TestOpenCreatesKeyWithRestrictedPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", ".secret.key")

	box, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if box == nil {
		t.Fatal("nil box")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	// POSIX permission bits are not meaningful on Windows, where the file
	// system reports the read-only attribute instead.
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("key file mode = %o, want 600", perm)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read key: %v", err)
	}
	if !strings.HasPrefix(string(raw), keyFileMagic) {
		t.Fatalf("key file lacks the current-format magic header")
	}

	// Reopening must reuse the same key, or previously encrypted secrets would
	// become unreadable.
	sealed, err := box.Encrypt("value", "x")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if plain, err := again.Decrypt(sealed, "x"); err != nil || plain != "value" {
		t.Fatalf("reopened box cannot decrypt: %v", err)
	}
}

func TestOpenRejectsCorruptKeyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".secret.key")
	if err := os.WriteFile(path, []byte("too-short"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("accepted a short key file")
	}
}

// TestAADBindsRecordIdentity: a v2 ciphertext transplanted to another record
// identity does not decrypt; tampering also fails.
func TestAADBindsRecordIdentity(t *testing.T) {
	box, _ := FromKey(make([]byte, KeySize))
	sealed, err := box.Encrypt("secret", "credential:1:main")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, "v2.") {
		t.Fatalf("ciphertext %q lacks the v2 prefix", sealed)
	}
	if _, err := box.Decrypt(sealed, "credential:1:other"); err == nil {
		t.Fatal("ciphertext decrypted under a different record identity")
	}
	if _, err := box.Decrypt(sealed, "credential:2:main"); err == nil {
		t.Fatal("ciphertext decrypted under a different provider")
	}
	tampered := sealed[:len(sealed)-2] + "AA"
	if _, err := box.Decrypt(tampered, "credential:1:main"); err == nil {
		t.Fatal("tampered ciphertext decrypted")
	}
}

// TestLegacyCipherStillDecrypts: pre-P36 ciphertexts (no prefix, no AAD)
// remain readable so old rows survive the upgrade.
func TestLegacyCipherStillDecrypts(t *testing.T) {
	key := make([]byte, KeySize)
	box, _ := FromKey(key)
	// Forge a legacy ciphertext the way the old code wrote it.
	legacy, err := box.Encrypt("old-secret", "")
	if err != nil {
		t.Fatal(err)
	}
	legacy = strings.TrimPrefix(legacy, "v2.")
	// The forged value still carries AAD="" in the GCM tag, which is exactly
	// what the old nil-AAD seal produced.
	if plain, err := box.Decrypt(legacy, "credential:9:whatever"); err != nil || plain != "old-secret" {
		t.Fatalf("legacy decrypt = %q, %v", plain, err)
	}
	if !IsLegacyCipher(legacy) {
		t.Fatal("IsLegacyCipher missed a legacy value")
	}
}

// TestLegacyKeyFileMigrates: a 32-raw-byte key file opens, reports the
// migration, is rewritten in the current format, and keeps decrypting.
func TestLegacyKeyFileMigrates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".secret.key")
	key := make([]byte, KeySize)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		t.Fatal(err)
	}
	oldBox, _ := FromKey(key)
	sealed, _ := oldBox.Encrypt("value", "x")

	box, migrated, err := OpenWithInfo(path)
	if err != nil || !migrated {
		t.Fatalf("OpenWithInfo = migrated %t, err %v", migrated, err)
	}
	if plain, err := box.Decrypt(sealed, "x"); err != nil || plain != "value" {
		t.Fatalf("decrypt after migration = %q, %v", plain, err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(raw), keyFileMagic) {
		t.Fatal("key file was not rewritten in the current format")
	}
	if _, migrated, err := OpenWithInfo(path); err != nil || migrated {
		t.Fatalf("second open migrated=%t err=%v, want no migration", migrated, err)
	}
}

// TestDualKeyFileDecryptsBoth: during rotation the keyring holds new+old and
// ciphertexts under either key decrypt; encryption uses the new key only.
func TestDualKeyFileDecryptsBoth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".secret.key")
	oldKey, _ := GenerateKey()
	newKey, _ := GenerateKey()
	oldBox, _ := FromKey(oldKey)
	sealedOld, _ := oldBox.Encrypt("before", "x")

	if err := WriteKeyFile(path, newKey, oldKey); err != nil {
		t.Fatal(err)
	}
	box, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := box.Decrypt(sealedOld, "x"); err != nil || plain != "before" {
		t.Fatalf("dual-key decrypt of old ciphertext = %q, %v", plain, err)
	}
	sealedNew, _ := box.Encrypt("after", "x")
	if _, err := oldBox.Decrypt(sealedNew, "x"); err == nil {
		t.Fatal("new ciphertext decrypts under the old key")
	}
	current, previous, err := LoadKeyring(path)
	if err != nil || string(current) != string(newKey) || string(previous) != string(oldKey) {
		t.Fatalf("LoadKeyring mismatch: %v", err)
	}
}
