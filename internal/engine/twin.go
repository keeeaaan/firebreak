package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/keeeaaan/firebreak/internal/adb"
	"github.com/keeeaaan/firebreak/internal/device"
	"github.com/keeeaaan/firebreak/internal/profile"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// TwinOptions configures `firebreak twin`.
type TwinOptions struct {
	CopyApps  bool     // pull and install apps missing on the target
	Exclude   []string // packages never to copy from the source
	Data      []string // packages whose app data should be migrated (needs live root on both)
	Reboot    bool
	FlushWait time.Duration
	BackupDir string
	Yes       bool
}

// TwinResult summarises a twin run.
type TwinResult struct {
	ToInstall    []device.App
	Installed    []string
	VersionDrift []string
	DataPlanned  []string
	DataDone     []string
	BackupDir    string
	Failed       []FailedItem
	Changed      bool
}

func (a TwinResult) failed() bool { return len(a.Failed) > 0 }

// Twin makes the target Stick's installed apps (and optionally app data) match
// the source Stick. APKs are pulled from the source — never from the internet —
// so "same as the other Stick" is literally true. Package names, versions and
// uids are always read from the live devices.
func Twin(ctx context.Context, src, dst *adb.Device, prof *profile.Profile, opts TwinOptions) (*TwinResult, error) {
	res := &TwinResult{}
	if src.Serial == "" || dst.Serial == "" {
		return nil, errors.New("twin needs explicit source and target serials (-s and -d)")
	}
	if src.Serial == dst.Serial {
		return nil, errors.New("source and target are the same device")
	}
	if opts.FlushWait <= 0 {
		opts.FlushWait = DefaultFlushWait
	}
	excluded := map[string]bool{}
	for _, p := range opts.Exclude {
		excluded[p] = true
	}
	for _, p := range opts.Data {
		if !safePkg(p) {
			return nil, fmt.Errorf("invalid package name in --data: %q", p)
		}
	}

	ui.Section("Reading both Sticks")
	ui.Info("source %s", src.Serial)
	srcState, err := device.Scan(ctx, src, prof.Settings, nil)
	if err != nil {
		return nil, fmt.Errorf("scan source %s: %w", src.Serial, err)
	}
	ui.Info("target %s", dst.Serial)
	dstState, err := device.Scan(ctx, dst, prof.Settings, nil)
	if err != nil {
		return nil, fmt.Errorf("scan target %s: %w", dst.Serial, err)
	}

	// Apps comparison (third-party packages on the source).
	dstPresent := dstState.PresentSet()
	dstThirdParty := map[string]device.App{}
	for _, a := range dstState.ThirdParty {
		dstThirdParty[a.Package] = a
	}
	srcThirdParty := map[string]device.App{}
	for _, a := range srcState.ThirdParty {
		srcThirdParty[a.Package] = a
	}
	var drift []string
	for _, a := range srcState.ThirdParty {
		if excluded[a.Package] {
			continue
		}
		if dstPresent[a.Package] {
			if b, ok := dstThirdParty[a.Package]; ok && a.VersionName != "" && b.VersionName != "" && a.VersionName != b.VersionName {
				drift = append(drift, fmt.Sprintf("%s: source %s, target %s (left as-is; versions are not synced)", a.Package, a.VersionName, b.VersionName))
			}
			continue
		}
		res.ToInstall = append(res.ToInstall, a)
	}
	// Data packages must exist on both sides.
	for _, p := range opts.Data {
		if !dstPresent[p] {
			return nil, fmt.Errorf("--data %s: package is not installed on the target %s", p, dst.Serial)
		}
		if _, ok := srcThirdParty[p]; !ok {
			// System packages are not in the -3 list; accept them only if pm path works.
			if out, err := src.Shell(ctx, "pm path "+p); err != nil || !strings.Contains(out, "package:") {
				return nil, fmt.Errorf("--data %s: package is not installed on the source %s", p, src.Serial)
			}
		}
	}
	res.DataPlanned = append([]string{}, opts.Data...)
	res.VersionDrift = drift

	// ---- Plan ----
	ui.Blank()
	ui.Section("Twin plan")
	ui.KV(os.Stdout, "source", "%s · %s (%s) · %d third-party apps", src.Serial, srcState.Model, srcState.BuildLabel(), len(srcState.ThirdParty))
	ui.KV(os.Stdout, "target", "%s · %s (%s) · %d third-party apps", dst.Serial, dstState.Model, dstState.BuildLabel(), len(dstState.ThirdParty))
	if !opts.CopyApps {
		ui.Note("app copying disabled (--no-apps)")
	} else if len(res.ToInstall) == 0 {
		ui.Good("no apps are missing on the target")
	} else {
		ui.Info("%d app(s) to copy from the source (APKs pulled from the source device):", len(res.ToInstall))
		for _, a := range res.ToInstall {
			v := a.VersionName
			if v == "" {
				v = "unknown version"
			}
			ui.Note("• %s (%s)", a.Package, v)
		}
	}
	for _, d := range drift {
		ui.Note("version differs — %s", d)
	}
	for _, p := range opts.Data {
		ui.Info("migrate data for %s: tar shared_prefs, files, no_backup, databases (no cache) → restore on target with its own uid + restorecon", p)
	}
	if len(opts.Data) > 0 {
		ui.Note("source temp root: %s · target temp root: %s", liveWord(srcState.Root), liveWord(dstState.Root))
		if !srcState.Root || !dstState.Root {
			ui.Warn("data migration needs a live temporary-root session on BOTH Sticks: `firebreak root -s <serial> --ghostlock-dir <dir>`")
		}
	}
	if len(excluded) > 0 {
		ui.Note("excluded packages: %s", strings.Join(keysOf(excluded), ", "))
	}

	ui.Blank()
	ui.Section("Execution")
	if !opts.Yes {
		return res, ErrDryRun
	}
	hasWork := (opts.CopyApps && len(res.ToInstall) > 0) || len(opts.Data) > 0
	if !hasWork {
		ui.Good("Nothing to do — the target already matches the source.")
		return res, nil
	}

	// Backup directory: target pre-restore data + both state snapshots.
	backup := opts.BackupDir
	if backup == "" {
		backup = fmt.Sprintf("firebreak-twin-backup-%s-%s", sanitizeSerial(dst.Serial), time.Now().Format("20060102-150405"))
	}
	if err := os.MkdirAll(backup, 0o700); err != nil {
		return res, fmt.Errorf("create backup dir: %w", err)
	}
	res.BackupDir = backup
	_ = srcState.Save(filepath.Join(backup, "source-state.json"))
	_ = dstState.Save(filepath.Join(backup, "target-state.json"))
	ui.Good("snapshots saved to %s/", backup)

	tmpDir, err := os.MkdirTemp("", "firebreak-twin-*")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(tmpDir)

	// ---- Apps ----
	if opts.CopyApps && len(res.ToInstall) > 0 {
		ui.Blank()
		ui.Info("Copying %d app(s) from the source…", len(res.ToInstall))
		for _, a := range res.ToInstall {
			if err := copyApp(ctx, src, dst, a, tmpDir); err != nil {
				res.Failed = append(res.Failed, FailedItem{Target: a.Package, Reason: err.Error()})
				ui.Bad("%s: %v", a.Package, err)
				continue
			}
			res.Installed = append(res.Installed, a.Package)
			res.Changed = true
			ui.Good("%s installed from the source (%s)", a.Package, orDash(a.VersionName))
		}
	}

	// ---- Data ----
	if len(opts.Data) > 0 && (!srcState.Root || !dstState.Root) {
		res.Failed = append(res.Failed, FailedItem{Target: "data migration", Reason: "temporary root is not live on both Sticks"})
		ui.Bad("data migration skipped: temporary root is not live on both Sticks")
	} else if len(opts.Data) > 0 {
		ui.Blank()
		ui.Info("Migrating app data for: %s", strings.Join(opts.Data, ", "))

		// 1. Back up the target's current data locally first (same tar routine).
		preDir := filepath.Join(backup, "target-pre-restore")
		_ = os.MkdirAll(preDir, 0o700)
		preTars, preErrs := tarAppData(ctx, dst, opts.Data, "fb-pre", preDir)
		for p, e := range preErrs {
			ui.Note("pre-restore backup for %s: %s (continuing)", p, e)
		}
		if len(preTars) > 0 {
			ui.Good("target's existing data backed up to %s/ (%d archive(s))", preDir, len(preTars))
		}

		// 2. Tar on the source and pull.
		srcTars, srcErrs := tarAppData(ctx, src, opts.Data, "fb-data", tmpDir)
		for _, p := range opts.Data {
			if e, bad := srcErrs[p]; bad {
				res.Failed = append(res.Failed, FailedItem{Target: p, Reason: "source tar: " + e})
				ui.Bad("%s: source tar failed: %s", p, e)
			}
		}

		// 3. Restore on the target.
		restorable := map[string]string{}
		var pkgs []string
		for _, p := range opts.Data {
			if path, ok := srcTars[p]; ok {
				restorable[p] = path
				pkgs = append(pkgs, p)
			}
		}
		uids := map[string]int{}
		for _, p := range pkgs {
			uid, err := packageUID(ctx, dst, p)
			if err != nil {
				res.Failed = append(res.Failed, FailedItem{Target: p, Reason: err.Error()})
				ui.Bad("%s: %v", p, err)
				continue
			}
			uids[p] = uid
		}
		done, fails := restoreAppData(ctx, dst, pkgs, uids, restorable)
		res.DataDone = append(res.DataDone, done...)
		for _, p := range done {
			res.Changed = true
			ui.Good("%s data restored (uid %d, ownership fixed, restorecon applied)", p, uids[p])
		}
		for _, f := range fails {
			res.Failed = append(res.Failed, f)
			ui.Bad("%s: %s", f.Target, f.Reason)
		}
	}

	// ---- Flush, optionally reboot ----
	if res.Changed {
		// Only package changes need the PackageManager flush wait; data-only
		// restores do not, but a sync is always harmless.
		if len(res.Installed) > 0 {
			if err := waitFlush(ctx, dst, opts.FlushWait); err != nil {
				res.Failed = append(res.Failed, FailedItem{Target: "flush wait", Reason: err.Error()})
				ui.Bad("flush wait: %v", err)
			}
		} else {
			_, _ = dst.Shell(ctx, "sync")
		}
		if opts.Reboot {
			for _, d := range []*adb.Device{dst, src} {
				ui.Info("rebooting %s…", d.Serial)
				if err := d.Reboot(ctx); err != nil {
					res.Failed = append(res.Failed, FailedItem{Target: "reboot " + d.Serial, Reason: err.Error()})
					ui.Bad("reboot %s: %v", d.Serial, err)
				}
			}
		}
	}

	ui.Blank()
	ui.Section("Summary")
	ui.KV(os.Stdout, "apps installed", "%d", len(res.Installed))
	ui.KV(os.Stdout, "data restored", "%d", len(res.DataDone))
	if len(res.VersionDrift) > 0 {
		ui.KV(os.Stdout, "version drift", "%d (left as-is)", len(res.VersionDrift))
	}
	if res.failed() {
		ui.KV(os.Stdout, "failed", "%d", len(res.Failed))
		for _, f := range res.Failed {
			ui.Bad("%s: %s", f.Target, f.Reason)
		}
	}
	if res.Changed {
		if opts.Reboot {
			ui.Note("Both Sticks rebooted; root is gone. Give the target ~20 s, then check its home screen and apps.")
		} else if len(res.DataDone) > 0 {
			ui.Note("Reboot the target when ready so the restored data is picked up cleanly; temporary root drops on reboot.")
		}
	}
	if res.failed() {
		return res, fmt.Errorf("%d twin action(s) failed", len(res.Failed))
	}
	return res, nil
}

func liveWord(b bool) string {
	if b {
		return "live"
	}
	return "not active"
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// copyApp pulls the source's APK(s) for app and installs them on the target.
func copyApp(ctx context.Context, src, dst *adb.Device, app device.App, tmpDir string) error {
	out, err := src.Shell(ctx, "pm path "+app.Package)
	if err != nil {
		return fmt.Errorf("pm path on source: %w", err)
	}
	var paths []string
	for _, l := range lines(out) {
		if strings.HasPrefix(l, "package:") {
			paths = append(paths, strings.TrimPrefix(l, "package:"))
		}
	}
	if len(paths) == 0 {
		return errors.New("source reported no APK path")
	}
	dir := filepath.Join(tmpDir, app.Package)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var local []string
	for i, p := range paths {
		localPath := filepath.Join(dir, fmt.Sprintf("%d-%s", i, filepath.Base(p)))
		if err := src.Pull(ctx, p, localPath); err != nil {
			return fmt.Errorf("pull %s: %w", p, err)
		}
		if fi, err := os.Stat(localPath); err != nil || fi.Size() == 0 {
			return fmt.Errorf("pulled APK %s is empty", p)
		}
		local = append(local, localPath)
	}
	args := []string{"install", "-r"}
	if len(local) > 1 {
		args = []string{"install-multiple", "-r"}
	}
	args = append(args, local...)
	instOut, err := dst.Run(ctx, args...)
	if err != nil || !strings.Contains(instOut, "Success") {
		reason := strings.TrimSpace(instOut)
		if err != nil {
			reason = err.Error()
		}
		return fmt.Errorf("install on target: %s", reason)
	}
	// Verify the installed version matches the source's.
	if app.VersionName != "" {
		if got, err := versionName(ctx, dst, app.Package); err == nil && got != "" && got != app.VersionName {
			return fmt.Errorf("installed version %s differs from source %s", got, app.VersionName)
		}
	}
	return nil
}

func versionName(ctx context.Context, dev *adb.Device, pkg string) (string, error) {
	out, err := dev.Shell(ctx, "dumpsys package "+pkg+" | grep -m1 'versionName=' | sed 's/.*versionName=//'")
	return strings.TrimSpace(out), err
}

func packageUID(ctx context.Context, dev *adb.Device, pkg string) (int, error) {
	out, err := dev.Shell(ctx, "dumpsys package "+pkg+" | grep -o 'userId=[0-9]*' | head -1 | cut -d= -f2")
	if err != nil {
		return 0, fmt.Errorf("read uid: %w", err)
	}
	var uid int
	if _, err := fmt.Sscanf(strings.TrimSpace(out), "%d", &uid); err != nil || uid <= 0 {
		return 0, fmt.Errorf("could not read uid for %s (got %q)", pkg, strings.TrimSpace(out))
	}
	return uid, nil
}

// tarAppData tars the state directories of pkgs on dev (as root) into
// /data/local/tmp/<prefix>-<pkg>.tar, pulls each archive into destDir and
// removes the on-device archives and script. It returns local paths for
// packages with data, and per-package errors for the rest.
func tarAppData(ctx context.Context, dev *adb.Device, pkgs []string, prefix, destDir string) (map[string]string, map[string]string) {
	tars := map[string]string{}
	errs := map[string]string{}

	var b strings.Builder
	b.WriteString("#!/system/bin/sh\n# firebreak: tar app state (no caches), as root\n")
	fmt.Fprintf(&b, "PREFIX=%s\n", prefix)
	b.WriteString("tar_one() {\n")
	b.WriteString("  p=$1\n")
	b.WriteString("  am force-stop \"$p\" 2>/dev/null\n")
	b.WriteString("  if [ ! -d \"/data/data/$p\" ]; then echo \"@@missing $p\"; return; fi\n")
	b.WriteString("  cd \"/data/data/$p\" || { echo \"@@missing $p\"; return; }\n")
	b.WriteString("  dirs=\"\"\n")
	b.WriteString("  for x in shared_prefs files no_backup databases; do [ -d \"$x\" ] && dirs=\"$dirs $x\"; done\n")
	b.WriteString("  if [ -z \"$dirs\" ]; then echo \"@@empty $p\"; return; fi\n")
	b.WriteString("  rm -f \"/data/local/tmp/$PREFIX-$p.tar\"\n")
	b.WriteString("  tar -cf \"/data/local/tmp/$PREFIX-$p.tar\" $dirs 2>/dev/null\n")
	b.WriteString("  if [ -s \"/data/local/tmp/$PREFIX-$p.tar\" ]; then echo \"@@tared $p\"; else echo \"@@fail $p\"; fi\n")
	b.WriteString("}\n")
	for _, p := range pkgs {
		if !safePkg(p) {
			continue
		}
		fmt.Fprintf(&b, "tar_one %s\n", p)
	}
	remote, err := pushScript(ctx, dev, b.String())
	if err != nil {
		for _, p := range pkgs {
			errs[p] = err.Error()
		}
		return tars, errs
	}
	defer removeRemote(ctx, dev, remote, true)

	out, err := runRemoteScript(ctx, dev, remote, true)
	if err != nil && strings.TrimSpace(out) == "" {
		for _, p := range pkgs {
			errs[p] = err.Error()
		}
		return tars, errs
	}

	status := map[string]string{}
	for _, l := range lines(out) {
		if !strings.HasPrefix(l, "@@") {
			continue
		}
		parts := strings.Fields(strings.TrimPrefix(l, "@@"))
		if len(parts) == 2 {
			status[parts[1]] = parts[0]
		}
	}
	for _, p := range pkgs {
		switch status[p] {
		case "tared":
			local := filepath.Join(destDir, prefix+"-"+p+".tar")
			remoteTar := fmt.Sprintf("%s/%s-%s.tar", RemoteDir, prefix, p)
			// Check on-device size first: a 0-byte tar must never be trusted.
			sz, _ := dev.Shell(ctx, fmt.Sprintf("wc -c < \"%s\" 2>/dev/null", remoteTar))
			if n := strings.TrimSpace(sz); n == "" || n == "0" {
				errs[p] = "tar on device is empty"
			} else if err := dev.Pull(ctx, remoteTar, local); err != nil {
				errs[p] = "pull: " + err.Error()
			} else if fi, err := os.Stat(local); err != nil || fi.Size() == 0 {
				errs[p] = "pulled tar is empty"
			} else {
				tars[p] = local
			}
			_, _ = dev.Shell(ctx, "su -c "+adb.Quote("rm -f "+remoteTar)+" 2>/dev/null")
		case "missing", "":
			errs[p] = "no app data directory"
		case "empty":
			errs[p] = "no state directories (shared_prefs/files/no_backup/databases)"
		case "fail":
			errs[p] = "tar failed on device"
		default:
			errs[p] = "unexpected status: " + status[p]
		}
	}
	return tars, errs
}

// restoreAppData pushes archives to dst and restores them as root, fixing
// ownership to each package's own uid and restoring SELinux labels.
func restoreAppData(ctx context.Context, dst *adb.Device, pkgs []string, uids map[string]int, tars map[string]string) ([]string, []FailedItem) {
	var done []string
	var fails []FailedItem
	if len(pkgs) == 0 {
		return done, fails
	}
	type item struct {
		pkg string
		uid int
	}
	var items []item
	for _, p := range pkgs {
		uid, ok := uids[p]
		if !ok {
			continue
		}
		local := tars[p]
		remoteTar := fmt.Sprintf("%s/fb-restore-%s.tar", RemoteDir, p)
		if err := dst.Push(ctx, local, remoteTar); err != nil {
			fails = append(fails, FailedItem{Target: p, Reason: "push tar: " + err.Error()})
			continue
		}
		// Guard against the "0 bytes with a success line" GhostLock failure mode.
		sz, _ := dst.Shell(ctx, fmt.Sprintf("wc -c < \"%s\" 2>/dev/null", remoteTar))
		if strings.TrimSpace(sz) == "" || strings.TrimSpace(sz) == "0" {
			fails = append(fails, FailedItem{Target: p, Reason: "pushed tar is 0 bytes — not restoring"})
			_, _ = dst.Shell(ctx, "su -c "+adb.Quote("rm -f "+remoteTar)+" 2>/dev/null")
			continue
		}
		items = append(items, item{p, uid})
	}
	if len(items) == 0 {
		return done, fails
	}

	var b strings.Builder
	b.WriteString("#!/system/bin/sh\n# firebreak: restore app state, fix ownership + SELinux labels\n")
	b.WriteString("RC=$(command -v restorecon 2>/dev/null || echo /system/bin/restorecon)\n")
	b.WriteString("restore_one() {\n")
	b.WriteString("  p=$1; uid=$2; tarf=$3\n")
	b.WriteString("  am force-stop \"$p\" 2>/dev/null\n")
	b.WriteString("  if [ ! -d \"/data/data/$p\" ]; then echo \"@@fail $p no-data-dir\"; rm -f \"$tarf\"; return; fi\n")
	b.WriteString("  rm -rf \"/data/data/$p/shared_prefs\" \"/data/data/$p/files\" \"/data/data/$p/no_backup\" \"/data/data/$p/databases\"\n")
	b.WriteString("  tar -xf \"$tarf\" -C \"/data/data/$p\" 2>/dev/null\n")
	b.WriteString("  if [ $? -ne 0 ]; then echo \"@@fail $p tar-extract\"; rm -f \"$tarf\"; return; fi\n")
	b.WriteString("  chown -R \"$uid:$uid\" \"/data/data/$p\" || { echo \"@@fail $p chown\"; rm -f \"$tarf\"; return; }\n")
	b.WriteString("  chmod 700 \"/data/data/$p\"\n")
	b.WriteString("  \"$RC\" -RF \"/data/data/$p\" 2>/dev/null\n")
	b.WriteString("  rm -f \"$tarf\"\n")
	b.WriteString("  echo \"@@restored $p\"\n")
	b.WriteString("}\n")
	for _, it := range items {
		fmt.Fprintf(&b, "restore_one %s %d %s/fb-restore-%s.tar\n", it.pkg, it.uid, RemoteDir, it.pkg)
	}
	b.WriteString("sync\n")

	remote, err := pushScript(ctx, dst, b.String())
	if err != nil {
		for _, it := range items {
			fails = append(fails, FailedItem{Target: it.pkg, Reason: "push restore script: " + err.Error()})
		}
		return done, fails
	}
	defer removeRemote(ctx, dst, remote, true)
	out, err := runRemoteScript(ctx, dst, remote, true)
	if err != nil && strings.TrimSpace(out) == "" {
		for _, it := range items {
			fails = append(fails, FailedItem{Target: it.pkg, Reason: err.Error()})
		}
		return done, fails
	}
	restored := map[string]bool{}
	failed := map[string]string{}
	for _, l := range lines(out) {
		parts := strings.Fields(l)
		if len(parts) >= 2 && parts[0] == "@@restored" {
			restored[parts[1]] = true
		}
		if len(parts) >= 3 && parts[0] == "@@fail" {
			failed[parts[1]] = parts[2]
		}
	}
	for _, it := range items {
		switch {
		case restored[it.pkg]:
			done = append(done, it.pkg)
		case failed[it.pkg] != "":
			fails = append(fails, FailedItem{Target: it.pkg, Reason: "restore: " + failed[it.pkg]})
		default:
			fails = append(fails, FailedItem{Target: it.pkg, Reason: "restore produced no confirmation"})
		}
	}
	return done, fails
}
