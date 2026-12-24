// Package engine holds Firebreak's plans and phases. Every phase is
// idempotent: it inspects the device first and only acts on differences.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/keeeaaan/firebreak/internal/adb"
	"github.com/keeeaaan/firebreak/internal/device"
	"github.com/keeeaaan/firebreak/internal/profile"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// RemoteDir is the one directory Firebreak pushes scratch files into.
const RemoteDir = "/data/local/tmp"

// DefaultFlushWait is how long to wait after package changes before a reboot.
// Fire OS's PackageManagerService writes package-restrictions.xml lazily
// (~10 s); rebooting sooner can resurrect packages.
const DefaultFlushWait = 25 * time.Second

// Env bundles the target device and profile for a run.
type Env struct {
	Dev  *adb.Device
	Prof *profile.Profile
}

// Scan reads the live device state, narrating progress to stderr.
func (e *Env) Scan(ctx context.Context) (*device.State, error) {
	return Scan(ctx, e, func(s string) { ui.NoteTo(os.Stderr, "%s…", s) })
}

// Scan reads the live device state with an optional progress logger.
func Scan(ctx context.Context, e *Env, logf func(string)) (*device.State, error) {
	return device.Scan(ctx, e.Dev, e.Prof.Settings, logf)
}

func randSuffix() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// pushScript writes a shell script to a local temp file, pushes it to the
// device's scratch directory and removes the local copy.
// Remote scripts are run with `sh <path>` so they never need an exec bit.
func pushScript(ctx context.Context, dev *adb.Device, content string) (string, error) {
	local := filepath.Join(os.TempDir(), "firebreak-"+randSuffix()+".sh")
	if err := os.WriteFile(local, []byte(content), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(local)
	remote := RemoteDir + "/firebreak-" + randSuffix() + ".sh"
	if err := dev.Push(ctx, local, remote); err != nil {
		return "", fmt.Errorf("push script: %w", err)
	}
	return remote, nil
}

// runRemoteScript runs `sh <remote>` as the shell user or as root.
func runRemoteScript(ctx context.Context, dev *adb.Device, remote string, root bool) (string, error) {
	cmd := "sh " + remote + " 2>&1"
	if root {
		return dev.Shell(ctx, "su -c "+adb.Quote(cmd))
	}
	return dev.Shell(ctx, cmd)
}

// removeRemote deletes a scratch file, as root when available.
func removeRemote(ctx context.Context, dev *adb.Device, remote string, root bool) {
	cmd := "rm -f " + remote
	if root {
		if out, err := dev.Shell(ctx, "su -c "+adb.Quote(cmd)+" 2>&1"); err == nil && strings.TrimSpace(out) == "" {
			return
		}
	}
	_, _ = dev.Shell(ctx, cmd)
}

// waitFlush pauses after package/settings changes so PackageManager can flush
// its restriction state before a reboot. It prints a quiet countdown.
func waitFlush(ctx context.Context, dev *adb.Device, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	if _, err := dev.Shell(ctx, "sync"); err != nil {
		return err
	}
	ui.Note("synced; waiting %s for PackageManager to flush package-restrictions.xml", d.Round(time.Second))
	deadline := time.Now().Add(d)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			break
		}
		step := left
		if step > 5*time.Second {
			step = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(step):
		}
		if l := time.Until(deadline); l > 0 {
			ui.Note("%ds remaining…", int(l.Seconds()+0.5))
		}
	}
	ui.Good("flush wait complete")
	return nil
}

// safePkg guards against injecting anything other than a package name into
// generated device scripts.
func safePkg(pkg string) bool { return profile.PackageNameValid(pkg) }

// lines splits cleaned adb output into non-empty trimmed lines.
func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// sanitizeSerial makes a device serial safe for use in a local directory name.
func sanitizeSerial(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, s)
	if s == "" {
		return "device"
	}
	return s
}
