package main

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// buildVersion is stamped at release time via -ldflags "-X main.buildVersion=X.Y.Z".
var buildVersion = "dev"

func resolveAppVersion() string {
	if v := strings.TrimSpace(buildVersion); v != "" && v != "dev" {
		return v
	}
	if runtime.GOOS == "darwin" {
		if exe, err := os.Executable(); err == nil {
			if v := bundleShortVersionFromExe(exe); v != "" {
				return v
			}
		}
	}
	return "dev"
}

func bundleShortVersionFromExe(exePath string) string {
	resolved, err := filepath.EvalSymlinks(exePath)
	if err != nil {
		resolved = exePath
	}
	macosDir := filepath.Dir(resolved)
	contentsDir := filepath.Dir(macosDir)
	appDir := filepath.Dir(contentsDir)
	if filepath.Base(macosDir) != "MacOS" || filepath.Base(contentsDir) != "Contents" || !strings.HasSuffix(appDir, ".app") || strings.HasSuffix(appDir, ".dev.app") {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(contentsDir, "Info.plist"))
	if err != nil {
		return ""
	}
	return parsePlistString(raw, "CFBundleShortVersionString")
}

func parsePlistString(data []byte, targetKey string) string {
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	var expectString bool
	for {
		tok, err := dec.Token()
		if err == io.EOF || err != nil {
			return ""
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "key":
			var key string
			if err := dec.DecodeElement(&key, &se); err == nil {
				expectString = strings.TrimSpace(key) == targetKey
			}
		case "string":
			var val string
			if err := dec.DecodeElement(&val, &se); err == nil && expectString {
				return strings.TrimSpace(val)
			}
			expectString = false
		default:
			expectString = false
		}
	}
}
