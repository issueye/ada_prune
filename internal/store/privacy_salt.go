package store

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// privacySaltSettingKey is the settings row holding the redaction
// placeholder salt, secretbox-encrypted. The salt makes placeholders
// stable across requests and restarts (upstream prompt-prefix caches
// survive), so it is a long-lived local secret: it never leaves through
// the API, logs, or the export bundle.
const privacySaltSettingKey = "privacy_placeholder_salt"

// privacySaltAAD binds the salt ciphertext to its settings row (P36).
const privacySaltAAD = "setting:" + privacySaltSettingKey

// privacySaltBytes is the generated salt length.
const privacySaltBytes = 32

// PrivacySalt returns the persistent placeholder salt, generating and
// storing it on first use. Concurrent first calls share one salt: the
// in-process mutex serialises them, and the insert-or-ignore plus
// re-read keeps a second process on the same database from minting a
// divergent one. A stored salt that no longer decrypts is an error, not
// a silent regeneration — callers fail closed, and the operator rotates
// explicitly through ResetPrivacySalt.
func (s *Store) PrivacySalt() ([]byte, error) {
	s.saltMu.Lock()
	defer s.saltMu.Unlock()
	if s.saltCache != nil {
		return append([]byte(nil), s.saltCache...), nil
	}
	if s.db == nil {
		return nil, errNoDatabase
	}
	box, err := s.boxOrError()
	if err != nil {
		return nil, err
	}
	stored, err := s.GetSetting(privacySaltSettingKey)
	if err != nil {
		return nil, err
	}
	if stored == "" {
		salt, err := generatePrivacySalt()
		if err != nil {
			return nil, err
		}
		cipher, err := box.Encrypt(base64.StdEncoding.EncodeToString(salt), privacySaltAAD)
		if err != nil {
			return nil, fmt.Errorf("store: encrypt privacy salt: %w", err)
		}
		if _, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO NOTHING`, privacySaltSettingKey, cipher); err != nil {
			return nil, translateErr(err)
		}
		// Re-read: if another process won the insert, its salt is the
		// persistent one and ours must be discarded.
		stored, err = s.GetSetting(privacySaltSettingKey)
		if err != nil {
			return nil, err
		}
		if stored == "" {
			return nil, errors.New("store: privacy salt vanished during creation")
		}
	}
	plain, err := box.Decrypt(stored, privacySaltAAD)
	if err != nil {
		return nil, fmt.Errorf("store: decrypt privacy salt: %w", err)
	}
	salt, err := base64.StdEncoding.DecodeString(plain)
	if err != nil || len(salt) < 16 {
		return nil, errors.New("store: privacy salt is malformed")
	}
	s.saltCache = salt
	return append([]byte(nil), salt...), nil
}

// ResetPrivacySalt rotates the placeholder salt: a fresh salt replaces
// the stored one (including an undecryptable one, which is the recovery
// path) and the cache, so the next request already uses it. Every
// placeholder changes; upstream prompt caches go cold once.
func (s *Store) ResetPrivacySalt() error {
	s.saltMu.Lock()
	defer s.saltMu.Unlock()
	if s.db == nil {
		return errNoDatabase
	}
	box, err := s.boxOrError()
	if err != nil {
		return err
	}
	salt, err := generatePrivacySalt()
	if err != nil {
		return err
	}
	cipher, err := box.Encrypt(base64.StdEncoding.EncodeToString(salt), privacySaltAAD)
	if err != nil {
		return fmt.Errorf("store: encrypt privacy salt: %w", err)
	}
	if err := s.SetSetting(privacySaltSettingKey, cipher); err != nil {
		return err
	}
	s.saltCache = salt
	return nil
}

func generatePrivacySalt() ([]byte, error) {
	salt := make([]byte, privacySaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("store: generate privacy salt: %w", err)
	}
	return salt, nil
}
