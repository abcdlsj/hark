package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParsePlistString(t *testing.T) {
	plist := `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
  <dict>
    <key>CFBundleIdentifier</key>
    <string>com.abcdlsj.hark</string>
    <key>CFBundleShortVersionString</key>
    <string>0.4.2</string>
  </dict>
</plist>`

	if got := parsePlistString([]byte(plist), "CFBundleShortVersionString"); got != "0.4.2" {
		t.Fatalf("got %q, want 0.4.2", got)
	}
	if got := parsePlistString([]byte(plist), "CFBundleIdentifier"); got != "com.abcdlsj.hark" {
		t.Fatalf("got %q, want com.abcdlsj.hark", got)
	}
	if got := parsePlistString([]byte(plist), "MissingKey"); got != "" {
		t.Fatalf("expected empty for missing key, got %q", got)
	}
}

func TestBundleShortVersionFromExe(t *testing.T) {
	tmp := t.TempDir()
	plist := `<plist version="1.0"><dict><key>CFBundleShortVersionString</key><string>0.3.0</string></dict></plist>`

	prodApp := filepath.Join(tmp, "Hark.app", "Contents")
	if err := os.MkdirAll(filepath.Join(prodApp, "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prodApp, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	prodExe := filepath.Join(prodApp, "MacOS", "Hark")
	if err := os.WriteFile(prodExe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := bundleShortVersionFromExe(prodExe); got != "0.3.0" {
		t.Fatalf("prod bundle version = %q, want 0.3.0", got)
	}

	devApp := filepath.Join(tmp, "Hark.dev.app", "Contents")
	if err := os.MkdirAll(filepath.Join(devApp, "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devApp, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	devExe := filepath.Join(devApp, "MacOS", "Hark")
	if err := os.WriteFile(devExe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := bundleShortVersionFromExe(devExe); got != "" {
		t.Fatalf("dev bundle should return empty version, got %q", got)
	}
}
