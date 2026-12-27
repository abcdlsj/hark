//go:build darwin

package secret

import (
	"os/exec"
	"strings"
)

// osKeychainAvailable checks whether the current macOS user session and HOME
// have a default login keychain before invoking /usr/bin/security write
// operations.
//
// When a process runs with an isolated HOME (for example in tests, headless
// scripts, or screenshot harnesses) without Library/Keychains/login.keychain-db,
// `security find-generic-password` still reports "item could not be found"
// (which go-keyring maps to ErrNotFound), and a subsequent `security
// add-generic-password` triggers macOS SecurityAgent's modal "Keychain Not
// Found / Reset To Defaults" alert. `security default-keychain` is a pure
// read-only query that fails cleanly without showing any UI.
func osKeychainAvailable() bool {
	out, err := exec.Command("/usr/bin/security", "default-keychain").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}
