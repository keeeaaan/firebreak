package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/keeeaaan/firebreak/internal/bundled"
	"github.com/keeeaaan/firebreak/internal/profile"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// AppsOptions configures `firebreak apps`.
type AppsOptions struct {
	Yes       bool
	Optional  bool     // include optional core apps and suggested apps
	Only      []string // install only these package names
	Reinstall bool
	Timeout   time.Duration
}

// AppsResult records what happened for each app.
type AppsResult struct {
	Installed []string
	Skipped   []string
	Manual    []string
	Failed    []FailedItem
}

// InstallApps installs the profile's core apps from their official URLs (or
// from the APK embedded in the binary for the Firebreak hub).
func InstallApps(ctx context.Context, env *Env, opts AppsOptions) (*AppsResult, error) {
	res := &AppsResult{}
	prof := env.Prof
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Minute
	}

	candidates := append([]profile.App{}, prof.CoreApps...)
	if opts.Optional {
		candidates = append(candidates, prof.SuggestedApps...)
	}
	only := map[string]bool{}
	for _, p := range opts.Only {
		only[p] = true
	}

	enabled := map[string]bool{}
	ui.Section("Apps")
	ui.Note("reading installed apps…")
	if out, err := env.Dev.Shell(ctx, "pm list packages -e"); err != nil {
		return nil, err
	} else {
		for _, p := range lines(out) {
			enabled[strings.TrimPrefix(p, "package:")] = true
		}
	}

	var todo []profile.App
	for _, a := range candidates {
		if len(only) > 0 {
			if !only[a.Package] {
				continue
			}
		} else if !a.Required && !opts.Optional {
			continue
		}
		if enabled[a.Package] && !opts.Reinstall {
			res.Skipped = append(res.Skipped, a.Name)
			continue
		}
		todo = append(todo, a)
	}
	ui.Blank()
	if len(todo) == 0 {
		ui.Good("nothing to install (already present: %d)", len(res.Skipped))
		return res, nil
	}
	for _, a := range todo {
		src := a.URL
		if a.Bundled {
			src = "bundled in firebreak"
		}
		if src == "" {
			src = "no download URL"
		}
		ui.Info("install %s (%s) — %s", a.Name, a.Package, src)
	}
	ui.Blank()
	if !opts.Yes {
		return res, ErrDryRun
	}

	client := &http.Client{Timeout: opts.Timeout}
	for _, a := range todo {
		var localPath string
		var cleanup func()
		switch {
		case a.Bundled:
			p, err := bundled.HubTempPath()
			if err != nil {
				res.Failed = append(res.Failed, FailedItem{Target: a.Package, Reason: err.Error()})
				ui.Bad("%s: %v", a.Name, err)
				continue
			}
			localPath = p
			cleanup = func() { _ = os.RemoveAll(filepath.Dir(p)) }
		case isDirectAPK(a.URL):
			p, err := downloadAPK(ctx, client, a.URL)
			if err != nil {
				res.Failed = append(res.Failed, FailedItem{Target: a.Package, Reason: err.Error()})
				ui.Bad("%s: download failed: %v", a.Name, err)
				continue
			}
			localPath = p
			cleanup = func() { _ = os.Remove(p) }
		default:
			msg := fmt.Sprintf("%s — no direct APK link; download it from %s and run: adb -s %s install -r <file>", a.Name, orDash(a.URL), env.Dev.Serial)
			res.Manual = append(res.Manual, msg)
			ui.Warn("%s", msg)
			continue
		}

		out, err := env.Dev.Run(ctx, "install", "-r", localPath)
		if cleanup != nil {
			cleanup()
		}
		if err != nil || !strings.Contains(out, "Success") {
			reason := strings.TrimSpace(out)
			if err != nil {
				reason = err.Error()
			}
			if strings.Contains(reason, "INSTALL_FAILED_VERSION_DOWNGRADE") {
				reason += " (refusing to downgrade; the installed version is newer — keeping it)"
			}
			res.Failed = append(res.Failed, FailedItem{Target: a.Package, Reason: reason})
			ui.Bad("%s: %s", a.Name, reason)
			continue
		}
		res.Installed = append(res.Installed, a.Package)
		ui.Good("%s installed (%s)", a.Name, a.Package)
	}

	ui.Blank()
	ui.Section("Summary")
	ui.KV(os.Stdout, "installed", "%d", len(res.Installed))
	ui.KV(os.Stdout, "already present", "%d", len(res.Skipped))
	if len(res.Manual) > 0 {
		ui.KV(os.Stdout, "manual", "%d", len(res.Manual))
		for _, m := range res.Manual {
			ui.Note("%s", m)
		}
	}
	if len(res.Failed) > 0 {
		ui.KV(os.Stdout, "failed", "%d", len(res.Failed))
		for _, f := range res.Failed {
			ui.Bad("%s: %s", f.Target, f.Reason)
		}
		return res, fmt.Errorf("%d app(s) failed to install", len(res.Failed))
	}
	if len(res.Installed) > 0 {
		ui.Note("Installed apps appear on the home screen after the next launcher refresh or reboot.")
	}
	return res, nil
}

func isDirectAPK(u string) bool {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return false
	}
	path := u
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	return strings.HasSuffix(strings.ToLower(path), ".apk")
}

// downloadAPK fetches a URL to a temp file, refusing responses over 400 MB.
func downloadAPK(ctx context.Context, client *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "firebreak")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %s from %s", resp.Status, url)
	}
	const maxBytes = 400 << 20
	f, err := os.CreateTemp("", "firebreak-*.apk")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxBytes+1))
	cerr := f.Close()
	if err != nil || cerr != nil {
		_ = os.Remove(f.Name())
		if err != nil {
			return "", err
		}
		return "", cerr
	}
	if n > maxBytes {
		_ = os.Remove(f.Name())
		return "", errors.New("APK larger than 400 MB; refusing to download")
	}
	if n < 1024 {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("download too small (%d bytes) — probably not an APK", n)
	}
	return f.Name(), nil
}
