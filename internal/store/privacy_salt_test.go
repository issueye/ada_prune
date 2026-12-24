package store

import (
	"bytes"
	"encoding/base64"
	"path/filepath"
	"sync"
	"testing"

	"github.com/learningdog1/ada_prune/internal/secretbox"
)

func TestPrivacySaltGeneratedOnceConcurrently(t *testing.T) {
	s := newTestStore(t)
	const n = 16
	salts := make([][]byte, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			salts[i], errs[i] = s.PrivacySalt()
		}()
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("PrivacySalt: %v", errs[i])
		}
		if len(salts[i]) != privacySaltBytes {
			t.Fatalf("salt length = %d, want %d", len(salts[i]), privacySaltBytes)
		}
		if !bytes.Equal(salts[i], salts[0]) {
			t.Fatalf("concurrent callers got different salts")
		}
	}
	// The stored row is ciphertext, never the salt itself.
	stored, err := s.GetSetting(privacySaltSettingKey)
	if err != nil || stored == "" {
		t.Fatalf("stored salt row missing: %q %v", stored, err)
	}
	if stored == base64.StdEncoding.EncodeToString(salts[0]) {
		t.Error("salt stored in plaintext")
	}
}

func TestPrivacySaltSurvivesReopen(t *testing.T) {
	box, err := secretbox.FromKey(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "prune.db")
	first := Open(path, box)
	if err := first.Migrate(); err != nil {
		t.Fatal(err)
	}
	salt, err := first.PrivacySalt()
	if err != nil {
		t.Fatal(err)
	}
	first.Close()

	second := Open(path, box)
	defer second.Close()
	if err := second.Migrate(); err != nil {
		t.Fatal(err)
	}
	again, err := second.PrivacySalt()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(salt, again) {
		t.Error("salt changed across reopen")
	}
}

func TestPrivacySaltDecryptFailureAndResetRecovery(t *testing.T) {
	s := newTestStore(t)
	original, err := s.PrivacySalt()
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt the stored ciphertext and drop the cache: loading must
	// fail (fail closed), not silently mint a replacement.
	if err := s.SetSetting(privacySaltSettingKey, "not-a-ciphertext"); err != nil {
		t.Fatal(err)
	}
	s.saltCache = nil
	if _, err := s.PrivacySalt(); err == nil {
		t.Fatal("corrupt salt loaded without error")
	}
	// Explicit rotation is the recovery path and yields a fresh salt.
	if err := s.ResetPrivacySalt(); err != nil {
		t.Fatal(err)
	}
	rotated, err := s.PrivacySalt()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(original, rotated) {
		t.Error("reset kept the old salt")
	}
}
