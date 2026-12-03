// Package secret stores placeholder values and workspace encryption keys in the
// operating system credential store: macOS Keychain, Windows Credential
// Manager, Linux Secret Service.
package secret

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
)

// Backend abstracts the OS credential store so unit tests never touch the real
// system keychain.
type Backend interface {
	Get(service, account string) (string, error)
	Set(service, account, value string) error
	Delete(service, account string) error
}

type keyringBackend struct{}

func (keyringBackend) Get(service, account string) (string, error) {
	return keyring.Get(service, account)
}
func (keyringBackend) Set(service, account, value string) error {
	return keyring.Set(service, account, value)
}
func (keyringBackend) Delete(service, account string) error {
	return keyring.Delete(service, account)
}

// MemoryBackend is an in-process credential store for tests.
type MemoryBackend struct {
	mu   sync.Mutex
	data map[string]string
}

// NewMemoryBackend returns an empty in-memory backend.
func NewMemoryBackend() *MemoryBackend {
	return &MemoryBackend{data: map[string]string{}}
}

func (m *MemoryBackend) Get(service, account string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[service+"/"+account]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (m *MemoryBackend) Set(service, account, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[service+"/"+account] = value
	return nil
}

func (m *MemoryBackend) Delete(service, account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, service+"/"+account)
	return nil
}

// Store maps (workspace, scope, key) to a credential entry. Values never land
// on disk in plain text.
type Store struct {
	root      string
	workspace string
	service   string
	backend   Backend

	mu         sync.Mutex
	historyKey []byte
}

// New returns a keychain store scoped to one workspace directory.
func New(workspaceRoot string) *Store {
	return NewWithBackend(workspaceRoot, keyringBackend{})
}

// NewMemory returns an in-memory store scoped to one workspace directory,
// intended for unit tests.
func NewMemory(workspaceRoot string) *Store {
	return NewWithBackend(workspaceRoot, NewMemoryBackend())
}

// NewWithBackend returns a store backed by the given credential backend.
func NewWithBackend(workspaceRoot string, backend Backend) *Store {
	if backend == nil {
		backend = keyringBackend{}
	}
	return &Store{
		root:      workspaceRoot,
		workspace: filepath.Base(workspaceRoot),
		service:   "hark",
		backend:   backend,
	}
}

// account is human-recognisable in Keychain Access while still collision-free
// across workspaces: base name plus scope and key.
func (s *Store) account(scope, key string) string {
	return fmt.Sprintf("%s/%s/%s", s.workspace, scope, key)
}

// Set writes a secret value.
func (s *Store) Set(scope, key, value string) error {
	return s.backend.Set(s.service, s.account(scope, key), value)
}

// Get reads a secret value. It returns an empty string with an error when the
// item is missing.
func (s *Store) Get(scope, key string) (string, error) {
	v, err := s.backend.Get(s.service, s.account(scope, key))
	if err != nil {
		return "", err
	}
	return v, nil
}

// Delete removes a secret value.
func (s *Store) Delete(scope, key string) error {
	err := s.backend.Delete(s.service, s.account(scope, key))
	if err != nil && !errors.Is(err, keyring.ErrNotFound) && !strings.Contains(err.Error(), "not found") {
		return err
	}
	return nil
}

const (
	internalScope  = "__internal__"
	historyKeyName = "history-master-key"
	historyKeySize = 32
)

// HistoryKey returns the 256-bit workspace master key used to seal sensitive
// request snapshots in history.db. It is stored as a single entry in the OS
// keychain so history never spams the keychain with per-run items.
//
// If the OS keychain is unavailable (for example in a headless container), it
// falls back to a 0600 key file inside the workspace directory.
func (s *Store) HistoryKey() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.historyKey) == historyKeySize {
		return s.historyKey, nil
	}

	raw, err := s.Get(internalScope, historyKeyName)
	if err == nil {
		key, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
		if decErr == nil && len(key) == historyKeySize {
			s.historyKey = key
			return key, nil
		}
	}

	// If the key is missing from keychain, generate and persist a fresh one.
	if err == nil || errors.Is(err, keyring.ErrNotFound) || strings.Contains(strings.ToLower(err.Error()), "not found") {
		key := make([]byte, historyKeySize)
		if _, randErr := rand.Read(key); randErr != nil {
			return nil, fmt.Errorf("generate history key: %w", randErr)
		}
		encoded := base64.StdEncoding.EncodeToString(key)
		if setErr := s.Set(internalScope, historyKeyName, encoded); setErr == nil {
			s.historyKey = key
			return key, nil
		}
	}

	// Fallback for headless environments without a system keyring daemon.
	key, fbErr := s.fallbackHistoryKey()
	if fbErr != nil {
		return nil, fmt.Errorf("history key unavailable: %w", fbErr)
	}
	s.historyKey = key
	return key, nil
}

func (s *Store) fallbackHistoryKey() ([]byte, error) {
	if s.root == "" {
		return nil, fmt.Errorf("no workspace root for fallback key")
	}
	path := filepath.Join(s.root, ".history.key")
	if raw, err := os.ReadFile(path); err == nil {
		key, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if decErr == nil && len(key) == historyKeySize {
			_ = os.Chmod(path, 0o600)
			return key, nil
		}
	}
	key := make([]byte, historyKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(encoded+"\n"), 0o600); err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return key, nil
}
