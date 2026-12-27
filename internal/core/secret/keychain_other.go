//go:build !darwin

package secret

func osKeychainAvailable() bool {
	return true
}
