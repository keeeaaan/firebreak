// Package bundled embeds Firebreak's own helper APK so `firebreak apps` works
// without downloading anything from a third party.
package bundled

import (
	_ "embed"
	"os"
	"path/filepath"
)

// HubAPK is the Firebreak TV Settings hub (com.kj.fstvsettings), built from
// source in apps/tv-settings-hub.
//
//go:embed tv-settings-hub.apk
var HubAPK []byte

// HubFileName is the on-disk name used when extracting the embedded APK.
const HubFileName = "firebreak-tv-settings-hub.apk"

// HubTempPath writes the embedded hub APK to a temp file and returns its path.
// The caller is responsible for removing the file.
func HubTempPath() (string, error) {
	dir, err := os.MkdirTemp("", "firebreak-hub-*")
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, HubFileName)
	if err := os.WriteFile(p, HubAPK, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return p, nil
}
