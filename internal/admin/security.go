package admin

import (
	"context"

	"github.com/issueye/ada_prune/internal/secretbox"
)

// RotateMasterKeyResult confirms a rotation. It never carries key material.
type RotateMasterKeyResult struct {
	Rotated     bool `json:"rotated"`
	Credentials int  `json:"credentials"`
	ClientKeys  int  `json:"clientKeys"`
}

// RotateMasterKey generates a fresh master key, re-encrypts every stored
// ciphertext under it and replaces the key file (P36). The key file first
// holds both keys, so a crash anywhere in the sequence still leaves every
// ciphertext readable; it ends holding only the new key.
func (s *Service) RotateMasterKey(ctx context.Context) (RotateMasterKeyResult, error) {
	path := s.d.Dirs.SecretKey
	current, _, err := secretbox.LoadKeyring(path)
	if err != nil {
		return RotateMasterKeyResult{}, Errorf(500, "master key file unreadable")
	}
	fresh, err := secretbox.GenerateKey()
	if err != nil {
		return RotateMasterKeyResult{}, Errorf(500, "master key generation failed")
	}
	newBox, err := secretbox.FromKey(fresh)
	if err != nil {
		return RotateMasterKeyResult{}, Errorf(500, "master key generation failed")
	}
	// Dual-key file first: from here on, either key decrypts everything.
	if err := secretbox.WriteKeyFile(path, fresh, current); err != nil {
		return RotateMasterKeyResult{}, Errorf(500, "master key file write failed")
	}
	counts, err := s.d.Store.RotateMasterKey(newBox)
	if err != nil {
		// Database rolled back; restore the single old key file. If even
		// that fails, the dual-key file still decrypts everything.
		_ = secretbox.WriteKeyFile(path, current, nil)
		return RotateMasterKeyResult{}, Errorf(500, "master key rotation failed; nothing was changed")
	}
	// Drop the old key. A failure here only leaves the dual-key file behind,
	// which the next rotation cleans up.
	_ = secretbox.WriteKeyFile(path, fresh, nil)
	return RotateMasterKeyResult{Rotated: true, Credentials: counts.Credentials, ClientKeys: counts.ClientKeys}, nil
}

// ClientKeyRevealView is the client-key copy switch state.
type ClientKeyRevealView struct {
	Enabled bool `json:"enabled"`
}

// ClientKeyReveal reports whether decryptable client-key copies are kept.
func (s *Service) ClientKeyReveal(ctx context.Context) (ClientKeyRevealView, error) {
	enabled, err := s.d.Store.ClientKeyRevealEnabled()
	if err != nil {
		return ClientKeyRevealView{}, translateStoreErr(err, "settings")
	}
	return ClientKeyRevealView{Enabled: enabled}, nil
}

// SetClientKeyReveal toggles the copy. Disabling erases stored copies
// immediately and irreversibly (see store.SetClientKeyRevealEnabled).
func (s *Service) SetClientKeyReveal(ctx context.Context, enabled bool) (ClientKeyRevealView, error) {
	if err := s.d.Store.SetClientKeyRevealEnabled(enabled); err != nil {
		return ClientKeyRevealView{}, translateStoreErr(err, "settings")
	}
	return ClientKeyRevealView{Enabled: enabled}, nil
}
