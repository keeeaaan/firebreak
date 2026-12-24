package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/keeeaaan/firebreak/internal/device"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// GhostLockURL is the pinned upstream Firebreak orchestrates for temporary root.
const GhostLockURL = "https://github.com/R0rt1z2/GhostLock"

// RootOptions configures the temporary-root phase.
type RootOptions struct {
	GhostlockDir string        // directory containing GhostLock's root.sh
	Timeout      time.Duration // overall budget for root.sh (default 10m)
	Wait         time.Duration // how long to poll for uid 0 after root.sh (default 60s)
}

// Root obtains a temporary-root session by orchestrating a GhostLock checkout
// the user built themselves. Firebreak ships no exploit code: it only runs
// the upstream `root.sh` against the selected device and checks the result.
//
// The root lasts until the next reboot. Firebreak never invokes GhostLock's
// preloader/LK/downgrade (kamakiri) scripts.
func Root(ctx context.Context, env *Env, opts RootOptions) error {
	serial := env.Dev.Serial
	ui.Section("Temporary root (GhostLock)")
	ui.Note("GhostLock is a third-party, flaky, temporary-root exploit. Firebreak only runs its root.sh;")
	ui.Note("root survives until the next reboot. Preloader/LK/kamakiri paths are never used.")
	ui.Blank()

	if device.HasRoot(ctx, env.Dev) {
		ui.Good("Temporary root is already live on %s (uid 0 until reboot).", serial)
		ui.Note("Next: `firebreak apply -s %s --yes`, then reboot the Stick.", serial)
		return nil
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Minute
	}
	if opts.Wait <= 0 {
		opts.Wait = 60 * time.Second
	}
	dir := opts.GhostlockDir
	if dir == "" {
		return errors.New("--ghostlock-dir is required: point it at your built GhostLock dist directory (contains root.sh)")
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	rootSh := filepath.Join(dir, "root.sh")
	if _, err := os.Stat(rootSh); err != nil {
		return fmt.Errorf("root.sh not found in %s — build GhostLock first:\n"+
			"  git clone --depth 1 --branch 4.4 %s.git\n"+
			"  cd GhostLock && PROJECT=mantis ./makedist.sh\n"+
			"  # then: firebreak root -s %s --ghostlock-dir GhostLock/dist/ghostlock-mantis-*/", dir, GhostLockURL, serial)
	}

	ui.Info("running upstream root.sh with ANDROID_SERIAL=%s (budget %s)…", serial, opts.Timeout)
	ui.Note("GhostLock reboots the Stick a few times; failures are normal — let it retry or re-run this command.")
	ui.Blank()

	runCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "sh", "root.sh", "15")
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = append(os.Environ(), "ANDROID_SERIAL="+serial, "ADB=adb")
	runErr := cmd.Run()
	if runErr != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			ui.Warn("root.sh hit the %s budget — checking whether root landed anyway…", opts.Timeout)
		} else {
			ui.Warn("root.sh exited with: %v — checking whether root landed anyway…", runErr)
		}
	}

	ui.Blank()
	ui.Info("waiting up to %s for `su -c id` to report uid 0…", opts.Wait)
	deadline := time.Now().Add(opts.Wait)
	var lastErr error
	for {
		// Re-check through the device directly; the context may have expired.
		checkCtx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		out, err := env.Dev.Shell(checkCtx, "su -c id 2>&1 | head -1")
		ccancel()
		lastErr = err
		if err == nil && len(out) >= 5 && out[:5] == "uid=0" {
			ui.Good("Temporary root is live on %s (uid 0 until reboot).", serial)
			ui.Blank()
			ui.Info("Next: `firebreak apply -s %s --yes` — it will sweep the protected packages,", serial)
			ui.Info("disable the dummy Settings handler and the child-profile ad service, then wait to flush.")
			ui.Note("Then reboot the Stick (the flush wait must pass first) and run `firebreak verify -s %s`.", serial)
			return nil
		}
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if lastErr != nil {
		return fmt.Errorf("temporary root did not come up (last adb error: %v). GhostLock is flaky — wait for the Stick to boot and run the command again", lastErr)
	}
	return errors.New("temporary root did not come up: `su -c id` never returned uid 0. GhostLock is flaky — wait for the Stick to finish booting and run the command again")
}

// Factories for tests.
var _ = exec.CommandContext
