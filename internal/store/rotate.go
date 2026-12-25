package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/issueye/ada_prune/internal/secretbox"
)

// RotationCounts reports how many ciphertexts a master-key rotation rewrote.
type RotationCounts struct {
	Credentials int `json:"credentials"`
	ClientKeys  int `json:"clientKeys"`
}

// RotateMasterKey re-encrypts every stored ciphertext (credentials,
// client-key copies, the privacy salt) from the current box to newBox in one
// transaction, then swaps the store's box. Any failure rolls the database
// back and leaves the old box in place. Legacy no-AAD ciphertexts come out
// in the v2 AAD format.
func (s *Store) RotateMasterKey(newBox *secretbox.Box) (RotationCounts, error) {
	if s.db == nil {
		return RotationCounts{}, errNoDatabase
	}
	if newBox == nil {
		return RotationCounts{}, errors.New("store: nil new secret box")
	}
	s.boxMu.Lock()
	defer s.boxMu.Unlock()
	oldBox, err := s.boxOrErrorLocked()
	if err != nil {
		return RotationCounts{}, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return RotationCounts{}, translateErr(err)
	}
	defer func() { _ = tx.Rollback() }()

	var counts RotationCounts

	credRows, err := tx.Query(`SELECT id, provider_id, name, secret_cipher FROM credentials`)
	if err != nil {
		return RotationCounts{}, translateErr(err)
	}
	type credRow struct {
		id, providerID int64
		name, cipher   string
	}
	var creds []credRow
	for credRows.Next() {
		var r credRow
		if err := credRows.Scan(&r.id, &r.providerID, &r.name, &r.cipher); err != nil {
			_ = credRows.Close()
			return RotationCounts{}, translateErr(err)
		}
		creds = append(creds, r)
	}
	if err := credRows.Err(); err != nil {
		_ = credRows.Close()
		return RotationCounts{}, translateErr(err)
	}
	_ = credRows.Close()
	for _, r := range creds {
		aad := credentialAAD(r.providerID, r.name)
		plain, err := oldBox.Decrypt(r.cipher, aad)
		if err != nil {
			return RotationCounts{}, fmt.Errorf("store: rotate credential %d: %w", r.id, err)
		}
		cipherText, err := newBox.Encrypt(plain, aad)
		if err != nil {
			return RotationCounts{}, fmt.Errorf("store: rotate credential %d: %w", r.id, err)
		}
		if _, err := tx.Exec(`UPDATE credentials SET secret_cipher = ? WHERE id = ?`, cipherText, r.id); err != nil {
			return RotationCounts{}, translateErr(err)
		}
		counts.Credentials++
	}

	keyRows, err := tx.Query(`SELECT id, key_hash, key_encrypted FROM client_keys
		WHERE key_encrypted IS NOT NULL AND key_encrypted <> ''`)
	if err != nil {
		return RotationCounts{}, translateErr(err)
	}
	type keyRow struct {
		id     int64
		hash   string
		cipher string
	}
	var keys []keyRow
	for keyRows.Next() {
		var r keyRow
		if err := keyRows.Scan(&r.id, &r.hash, &r.cipher); err != nil {
			_ = keyRows.Close()
			return RotationCounts{}, translateErr(err)
		}
		keys = append(keys, r)
	}
	if err := keyRows.Err(); err != nil {
		_ = keyRows.Close()
		return RotationCounts{}, translateErr(err)
	}
	_ = keyRows.Close()
	for _, r := range keys {
		aad := "clientkey:" + r.hash
		plain, err := oldBox.Decrypt(r.cipher, aad)
		if err != nil {
			return RotationCounts{}, fmt.Errorf("store: rotate client key %d: %w", r.id, err)
		}
		cipherText, err := newBox.Encrypt(plain, aad)
		if err != nil {
			return RotationCounts{}, fmt.Errorf("store: rotate client key %d: %w", r.id, err)
		}
		if _, err := tx.Exec(`UPDATE client_keys SET key_encrypted = ? WHERE id = ?`, cipherText, r.id); err != nil {
			return RotationCounts{}, translateErr(err)
		}
		counts.ClientKeys++
	}

	var saltCipher string
	err = tx.QueryRow(`SELECT value FROM settings WHERE key = ?`, privacySaltSettingKey).Scan(&saltCipher)
	switch {
	case err == nil && saltCipher != "":
		plain, err := oldBox.Decrypt(saltCipher, privacySaltAAD)
		if err != nil {
			return RotationCounts{}, fmt.Errorf("store: rotate privacy salt: %w", err)
		}
		cipherText, err := newBox.Encrypt(plain, privacySaltAAD)
		if err != nil {
			return RotationCounts{}, fmt.Errorf("store: rotate privacy salt: %w", err)
		}
		if _, err := tx.Exec(`UPDATE settings SET value = ? WHERE key = ?`, cipherText, privacySaltSettingKey); err != nil {
			return RotationCounts{}, translateErr(err)
		}
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return RotationCounts{}, translateErr(err)
	}

	if err := tx.Commit(); err != nil {
		return RotationCounts{}, translateErr(err)
	}
	s.box = newBox
	return counts, nil
}
