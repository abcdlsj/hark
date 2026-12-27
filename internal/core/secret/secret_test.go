package secret

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type failingBackend struct{}

func (failingBackend) Get(string, string) (string, error) { return "", errors.New("keyring unavailable") }
func (failingBackend) Set(string, string, string) error   { return errors.New("keyring unavailable") }
func (failingBackend) Delete(string, string) error        { return errors.New("keyring unavailable") }

type countingBackend struct {
	gets int
	sets int
	err  error
}

func (c *countingBackend) Get(string, string) (string, error) {
	c.gets++
	return "", c.err
}
func (c *countingBackend) Set(string, string, string) error {
	c.sets++
	return c.err
}
func (c *countingBackend) Delete(string, string) error {
	return c.err
}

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

func TestHistoryKeyReusesFallbackWithoutProbingBackend(t *testing.T) {
	dir := t.TempDir()
	b1 := &countingBackend{err: ErrKeychainUnavailable}
	s1 := NewWithBackend(dir, b1)
	key1, err := s1.HistoryKey()
	if err != nil {
		t.Fatalf("first HistoryKey: %v", err)
	}
	if b1.sets != 0 {
		t.Fatalf("expected 0 Set calls when backend reports ErrKeychainUnavailable, got %d", b1.sets)
	}

	b2 := &countingBackend{err: errors.New("should not be called")}
	s2 := NewWithBackend(dir, b2)
	key2, err := s2.HistoryKey()
	if err != nil {
		t.Fatalf("second HistoryKey: %v", err)
	}
	if !bytes.Equal(key1, key2) {
		t.Fatal("reloaded fallback key mismatch")
	}
	if b2.gets != 0 || b2.sets != 0 {
		t.Fatalf("expected 0 backend calls when .history.key exists, got gets=%d sets=%d", b2.gets, b2.sets)
	}
}

func TestKeychainDisabledByEnv(t *testing.T) {
	t.Setenv("HARK_NO_KEYCHAIN", "1")
	dir := t.TempDir()
	s := New(dir)

	if _, err := s.Get("global", "token"); !errors.Is(err, ErrKeychainUnavailable) {
		t.Fatalf("Get err = %v, want ErrKeychainUnavailable", err)
	}
	if err := s.Set("global", "token", "val"); !errors.Is(err, ErrKeychainUnavailable) {
		t.Fatalf("Set err = %v, want ErrKeychainUnavailable", err)
	}
	key, err := s.HistoryKey()
	if err != nil || len(key) != historyKeySize {
		t.Fatalf("HistoryKey with HARK_NO_KEYCHAIN=1: len=%d err=%v", len(key), err)
	}
}

func TestIsolatedHomeMacOSKeychainFallsBackWithoutPrompt(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin-only default-keychain probe")
	}
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	s := New(dir)

	if _, err := s.Get("global", "token"); !errors.Is(err, ErrKeychainUnavailable) {
		t.Fatalf("Get in isolated HOME: err = %v, want ErrKeychainUnavailable", err)
	}
	if err := s.Set("global", "token", "val"); !errors.Is(err, ErrKeychainUnavailable) {
		t.Fatalf("Set in isolated HOME: err = %v, want ErrKeychainUnavailable", err)
	}
	key1, err := s.HistoryKey()
	if err != nil || len(key1) != historyKeySize {
		t.Fatalf("HistoryKey in isolated HOME: len=%d err=%v", len(key1), err)
	}
	key2, err := New(dir).HistoryKey()
	if err != nil || !bytes.Equal(key1, key2) {
		t.Fatalf("reloaded HistoryKey mismatch: err=%v", err)
	}
}
