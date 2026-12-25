// Package secretbox encrypts upstream credentials at rest and masks them on the
// way out.
//
// Key material lives in data/.secret.key. The current format (P36) is a magic
// header plus a JSON keyring {"current": b64, "previous": b64?}; on Windows
// the payload is DPAPI-protected for the current user, elsewhere the file is
// 0600. A legacy file holding 32 raw bytes is migrated on open. The previous
// key exists only during master-key rotation, so a crash mid-rotation still
// leaves every ciphertext readable.
//
// Ciphertexts are "v2." + base64(nonce||AES-256-GCM) with the record identity
// as AAD, so a ciphertext copied onto another row does not decrypt. Legacy
// ciphertexts without the prefix (no AAD) still decrypt and are upgraded on
// their next write or rotation. Losing the key file means losing the
// ciphertext: it is not derivable from anything else on disk, by design.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// KeySize is the AES-256 key length.
const KeySize = 32

// ErrNoKey means the key file is missing or malformed.
var ErrNoKey = errors.New("secretbox: invalid key file")

const (
	keyFileMagic   = "APK1\n"
	cipherPrefixV2 = "v2."
)

// Box encrypts and decrypts short secrets with AES-256-GCM. Encryption always
// uses the current key; decryption also tries the previous key when a
// rotation left one in the keyring.
type Box struct {
	aead      cipher.AEAD
	fallbacks []cipher.AEAD
}

// keyring is the on-disk payload (before platform protection).
type keyring struct {
	Current  string `json:"current"`
	Previous string `json:"previous,omitempty"`
}

// Open loads the key at path, creating it when absent and migrating a legacy
// raw key file to the current format.
func Open(path string) (*Box, error) {
	box, _, err := OpenWithInfo(path)
	return box, err
}

// OpenWithInfo is Open reporting whether a legacy key file was migrated, so
// the caller can log it explicitly.
func OpenWithInfo(path string) (*Box, bool, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		ring, legacy, err := parseKeyFile(raw)
		if err != nil {
			return nil, false, fmt.Errorf("%w: %s: %v", ErrNoKey, path, err)
		}
		box, err := boxFromKeyring(ring)
		if err != nil {
			return nil, false, err
		}
		if legacy {
			// Rewrite in the current format (DPAPI-wrapped on Windows).
			// A failed rewrite keeps the legacy file usable; the next
			// start retries the migration.
			if err := writeKeyRing(path, ring); err != nil {
				return box, false, nil
			}
			return box, true, nil
		}
		return box, false, nil
	}
	if !os.IsNotExist(err) {
		return nil, false, fmt.Errorf("secretbox: read key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, false, fmt.Errorf("secretbox: create directory: %w", err)
	}
	key, err := GenerateKey()
	if err != nil {
		return nil, false, err
	}
	ring := keyring{Current: base64.StdEncoding.EncodeToString(key)}
	if err := writeKeyFileExclusive(path, ring); err != nil {
		if os.IsExist(err) {
			return OpenWithInfo(path)
		}
		return nil, false, err
	}
	box, err := boxFromKeyring(ring)
	return box, false, err
}

// LoadKeyring reads the current keyring without migrating, for rotation.
func LoadKeyring(path string) (current, previous []byte, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("secretbox: read key: %w", err)
	}
	ring, _, err := parseKeyFile(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %s: %v", ErrNoKey, path, err)
	}
	current, err = decodeKey(ring.Current)
	if err != nil {
		return nil, nil, err
	}
	if ring.Previous != "" {
		previous, err = decodeKey(ring.Previous)
		if err != nil {
			return nil, nil, err
		}
	}
	return current, previous, nil
}

// WriteKeyFile atomically replaces the key file with the given keys
// (previous may be nil). The write goes through a temp file plus rename so a
// crash never leaves a torn key.
func WriteKeyFile(path string, current, previous []byte) error {
	ring := keyring{Current: base64.StdEncoding.EncodeToString(current)}
	if len(previous) > 0 {
		ring.Previous = base64.StdEncoding.EncodeToString(previous)
	}
	return writeKeyRing(path, ring)
}

func writeKeyRing(path string, ring keyring) error {
	data, err := encodeKeyFile(ring)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("secretbox: write key: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("secretbox: replace key: %w", err)
	}
	return nil
}

func writeKeyFileExclusive(path string, ring keyring) error {
	data, err := encodeKeyFile(ring)
	if err != nil {
		return err
	}
	// O_EXCL makes two concurrent starts fail loudly instead of overwriting a
	// key that already encrypted data.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("secretbox: write key: %w", err)
	}
	return nil
}

func encodeKeyFile(ring keyring) ([]byte, error) {
	payload, err := json.Marshal(ring)
	if err != nil {
		return nil, fmt.Errorf("secretbox: encode keyring: %w", err)
	}
	protected, err := protectKeyPayload(payload)
	if err != nil {
		return nil, err
	}
	return append([]byte(keyFileMagic), protected...), nil
}

// parseKeyFile accepts the current format and the legacy 32 raw bytes.
func parseKeyFile(raw []byte) (keyring, bool, error) {
	if strings.HasPrefix(string(raw), keyFileMagic) {
		payload, err := unprotectKeyPayload(raw[len(keyFileMagic):])
		if err != nil {
			return keyring{}, false, err
		}
		var ring keyring
		if err := json.Unmarshal(payload, &ring); err != nil {
			return keyring{}, false, fmt.Errorf("decode keyring: %w", err)
		}
		if ring.Current == "" {
			return keyring{}, false, errors.New("keyring has no current key")
		}
		return ring, false, nil
	}
	if len(raw) == KeySize {
		return keyring{Current: base64.StdEncoding.EncodeToString(raw)}, true, nil
	}
	return keyring{}, false, fmt.Errorf("holds %d bytes, want a %d-byte legacy key or the current format", len(raw), KeySize)
}

func decodeKey(encoded string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != KeySize {
		return nil, fmt.Errorf("%w: key material is not %d bytes", ErrNoKey, KeySize)
	}
	return key, nil
}

func boxFromKeyring(ring keyring) (*Box, error) {
	current, err := decodeKey(ring.Current)
	if err != nil {
		return nil, err
	}
	box, err := FromKey(current)
	if err != nil {
		return nil, err
	}
	if ring.Previous != "" {
		previous, err := decodeKey(ring.Previous)
		if err != nil {
			return nil, err
		}
		prev, err := FromKey(previous)
		if err != nil {
			return nil, err
		}
		box.fallbacks = []cipher.AEAD{prev.aead}
	}
	return box, nil
}

// FromKey builds a Box from raw key material. It is the test-friendly entry
// point.
func FromKey(key []byte) (*Box, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("secretbox: key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secretbox: cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secretbox: gcm: %w", err)
	}
	return &Box{aead: aead}, nil
}

// WithFallback returns a box that encrypts with this box's key and also
// decrypts with the fallback's key (rotation crash window).
func (b *Box) WithFallback(fallback *Box) *Box {
	if b == nil || fallback == nil {
		return b
	}
	out := *b
	out.fallbacks = append([]cipher.AEAD{fallback.aead}, fallback.fallbacks...)
	return &out
}

// GenerateKey returns fresh random key material.
func GenerateKey() ([]byte, error) {
	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("secretbox: generate key: %w", err)
	}
	return key, nil
}

// Encrypt seals plaintext bound to the record identity aad, returning the v2
// format. The same ciphertext under a different identity does not decrypt.
func (b *Box) Encrypt(plaintext, aad string) (string, error) {
	if b == nil {
		return "", errors.New("secretbox: nil box")
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("secretbox: nonce: %w", err)
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return cipherPrefixV2 + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt. Legacy ciphertexts (no v2 prefix, no AAD) still
// decrypt so pre-P36 rows keep working until their next write or rotation.
func (b *Box) Decrypt(encoded, aad string) (string, error) {
	if b == nil {
		return "", errors.New("secretbox: nil box")
	}
	legacy := !strings.HasPrefix(encoded, cipherPrefixV2)
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(encoded, cipherPrefixV2))
	if err != nil {
		return "", fmt.Errorf("secretbox: decode: %w", err)
	}
	var additional []byte
	if !legacy {
		additional = []byte(aad)
	}
	keys := append([]cipher.AEAD{b.aead}, b.fallbacks...)
	var lastErr error
	for _, aead := range keys {
		ns := aead.NonceSize()
		if len(raw) < ns {
			return "", errors.New("secretbox: ciphertext too short")
		}
		plain, err := aead.Open(nil, raw[:ns], raw[ns:], additional)
		if err == nil {
			return string(plain), nil
		}
		lastErr = err
	}
	return "", fmt.Errorf("secretbox: open: %w", lastErr)
}

// IsLegacyCipher reports whether a stored ciphertext predates the v2 AAD
// format.
func IsLegacyCipher(encoded string) bool {
	return !strings.HasPrefix(encoded, cipherPrefixV2)
}

// Mask keeps the first 8 and last 4 characters of a secret, like
// user_abcd1234…wxyz. Short secrets are hidden entirely: a mask that still shows
// most of a five-character key is not a mask.
func Mask(secret string) string {
	if secret == "" {
		return ""
	}
	runes := []rune(secret)
	switch {
	case len(runes) <= 4:
		return "…"
	case len(runes) <= 14:
		return string(runes[:4]) + "…"
	default:
		return string(runes[:8]) + "…" + string(runes[len(runes)-4:])
	}
}

// IsMask reports whether a value looks like the output of Mask. Update
// endpoints use it to mean "keep the stored secret".
func IsMask(v string) bool {
	return strings.HasSuffix(v, "…") || strings.Contains(v, "…")
}
