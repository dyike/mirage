package mirage

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Embed the packaging metadata so every build path and platform uses the same
// version without relying on optional linker flags or a runtime config file.
//
//go:embed keel.json
var packageMetadata []byte

// buildTime can optionally be set via -ldflags "-X github.com/dyike/mirage.buildTime=...".
var buildTime string

// Version returns the release version and build number shown in the client.
var Version = sync.OnceValue(func() string {
	var metadata struct {
		Version string `json:"version"`
		Build   int    `json:"build"`
	}
	if err := json.Unmarshal(packageMetadata, &metadata); err != nil {
		panic("decode embedded Mirage version: " + err.Error())
	}
	return fmt.Sprintf("%s (Build %d)", metadata.Version, metadata.Build)
})

// BuiltAt returns the build/packaging timestamp in local time.
var BuiltAt = sync.OnceValue(func() string {
	if buildTime != "" {
		return buildTime
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	info, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return info.ModTime().Local().Format("2006-01-02 15:04")
})

// InstalledAt returns the app bundle directory timestamp in local time,
// which reflects when the app was installed or updated on the device.
var InstalledAt = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	info, err := os.Stat(filepath.Dir(exe))
	if err != nil {
		return ""
	}
	return info.ModTime().Local().Format("2006-01-02 15:04")
})
