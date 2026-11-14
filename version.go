package mirage

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

// Embed the packaging metadata so every build path and platform uses the same
// version without relying on optional linker flags or a runtime config file.
//
//go:embed keel.json
var packageMetadata []byte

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
