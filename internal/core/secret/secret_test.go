package secret

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type failingBackend struct{}

func (failingBackend) Get(string, string) (string, error) { return "", errors.New("keyring unavailable") }
func (failingBackend) Set(string, string, string) error   { return errors.New("keyring unavailable") }
func (failingBackend) Delete(string, string) error        { return errors.New("keyring unavailable") }

func TestSealAndOpenRoundTrip(t *testing.T) {
	s := NewMemory("/tmp/ws")
	key, err := s.HistoryKey()
	if err != nil {
		t.Fatalf("HistoryKey: %v", err)
	}
	if len(key) != 32 {
		t.Fatalf("expected 32-byte key, got %d", len(key))
	}
	// Second call returns the exact same persisted key.
	key2, err := s.HistoryKey()
	if err != nil {
		t.Fatalf("HistoryKey 2: %v", err)
	}
	if !bytes.Equal(key, key2) {
		t.Fatal("HistoryKey changed across calls")
	}

	plain := []byte(`{"method":"POST","url":"https://api.example.com","headers":[{"key":"Authorization","value":"Bearer sk-secret"}]}`)
	sealed, err := Seal(key, plain)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if bytes.Contains(sealed, []byte("sk-secret")) {
		t.Fatal("sealed payload leaked plaintext secret")
	}
	got, err := Open(key, sealed)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round-trip mismatch: got %q", got)
	}
}

func TestHistoryKeyFallbackPermissions(t *testing.T) {
	dir := t.TempDir()
	s := NewWithBackend(dir, failingBackend{})
	key, err := s.HistoryKey()
	if err != nil {
		t.Fatalf("fallback HistoryKey: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, ".history.key"))
	if err != nil {
		t.Fatalf("stat fallback key: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 perms on .history.key, got %o", perm)
	}
	// Re-open with a fresh store reads the same key.
	s2 := NewWithBackend(dir, failingBackend{})
	key2, err := s2.HistoryKey()
	if err != nil {
		t.Fatalf("re-open fallback HistoryKey: %v", err)
	}
	if !bytes.Equal(key, key2) {
		t.Fatal("fallback key mismatch after reload")
	}
}
