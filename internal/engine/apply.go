package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/keeeaaan/firebreak/internal/adb"
	"github.com/keeeaaan/firebreak/internal/profile"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// ErrDryRun is returned by Apply when --yes was not given. Nothing was written.
var ErrDryRun = errors.New("dry run: nothing was changed")

// ApplyOptions configures one apply run.
type ApplyOptions struct {
	Yes       bool
	FlushWait time.Duration
	Reboot    bool
	BackupDir string // empty = auto-named directory in the current directory
	NoBackup  bool
	Phases    []string // settings, debloat, components, home (empty = all)
}

// ApplyResult records what an apply run actually changed on the device.
type ApplyResult struct {
	Removed         []string
	RootRemoved     []string
	SettingsWritten []string
	ComponentsDone  []string
	UserDisables    []string
	HomeSet         bool
	SkippedRoot     []string
	Failed          []FailedItem
	Changed         bool
	NeedsReboot     bool
}

// FailedItem is a single action that did not succeed.
type FailedItem struct {
	Target string
	Reason string
}

func phaseEnabled(phases []string, name string) bool {
	if len(phases) == 0 {
		return true
	}
	for _, p := range phases {
		if p == name {
			return true
		}
	}
	return false
}

// Apply runs the profile's phases against the device. It is idempotent: with
// --yes it re-scans, builds a plan and only acts on real differences.
func Apply(ctx context.Context, env *Env, opts ApplyOptions) (*ApplyResult, error) {
	res := &ApplyResult{}
	st, err := env.Scan(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := BuildPlan(ctx, env.Dev, env.Prof, st)
	if err != nil {
		return nil, err
	}
	ui.Blank()
	plan.Render(os.Stdout)

	ui.Blank()
	ui.Section("Execution")
	if !plan.Compatible {
		return res, fmt.Errorf("refusing to apply: profile %s does not match this device", env.Prof.ID)
	}
	if !opts.Yes {
		return res, ErrDryRun
	}
	if plan.Empty() {
		ui.Good("Nothing to do — device already matches the profile.")
		return res, nil
	}

	if !opts.NoBackup {
		dir := opts.BackupDir
		if dir == "" {
			dir = fmt.Sprintf("firebreak-backup-%s-%s", sanitizeSerial(st.Serial), time.Now().Format("20060102-150405"))
		}
		if err := writeBackup(dir, env.Prof, st, plan); err != nil {
			return res, fmt.Errorf("write backup: %w", err)
		}
		ui.Good("snapshot saved to %s/ (state.json, plan.txt)", dir)
	}

	// Phases.
	if phaseEnabled(opts.Phases, "settings") && len(plan.Settings) > 0 {
		applySettings(ctx, env, plan, res)
	}
	if phaseEnabled(opts.Phases, "debloat") && (len(plan.Remove) > 0 || len(plan.RemoveRoot) > 0) {
		applyDebloat(ctx, env, plan, res)
	}
	if phaseEnabled(opts.Phases, "components") && (len(plan.CompPending) > 0 || len(plan.UserDisables) > 0) {
		applyComponents(ctx, env, plan, res)
	}
	if phaseEnabled(opts.Phases, "home") && plan.HomeChange != "" {
		out, err := env.Dev.Shell(ctx, "cmd package set-home-activity --user 0 "+plan.HomeChange)
		if err != nil {
			res.Failed = append(res.Failed, FailedItem{Target: "home", Reason: err.Error()})
			ui.Bad("home: %v", err)
		} else if strings.Contains(strings.ToLower(out), "error") || strings.Contains(strings.ToLower(out), "exception") {
			res.Failed = append(res.Failed, FailedItem{Target: "home", Reason: out})
			ui.Bad("home: %s", out)
		} else {
			res.HomeSet = true
			res.Changed = true
			ui.Good("home activity set to %s", plan.HomeChange)
		}
	}

	// Root-only work that had no live root.
	if plan.NeedsRoot() && !st.Root {
		if len(plan.RemoveRoot) > 0 {
			res.SkippedRoot = append(res.SkippedRoot, plan.RemoveRoot...)
		}
		for _, c := range plan.CompPending {
			res.SkippedRoot = append(res.SkippedRoot, c)
		}
		for _, u := range plan.UserDisables {
			res.SkippedRoot = append(res.SkippedRoot, fmt.Sprintf("%s (user %d)", u.Package, u.User))
		}
	}

	if res.Changed {
		res.NeedsReboot = true
		if err := waitFlush(ctx, env.Dev, opts.FlushWait); err != nil {
			res.Failed = append(res.Failed, FailedItem{Target: "flush wait", Reason: err.Error()})
			ui.Bad("flush wait: %v", err)
		}
		if opts.Reboot {
			ui.Info("rebooting %s and waiting for it to return…", env.Dev.Serial)
			if err := env.Dev.Reboot(ctx); err != nil {
				res.Failed = append(res.Failed, FailedItem{Target: "reboot", Reason: err.Error()})
				ui.Bad("reboot: %v", err)
			} else {
				ui.Good("device is back; give it ~20 s, then run `firebreak verify`")
			}
		}
	}

	ui.Blank()
	ui.Section("Summary")
	ui.KV(os.Stdout, "uninstalled", "%d as shell, %d as root", len(res.Removed), len(res.RootRemoved))
	ui.KV(os.Stdout, "settings written", "%d", len(res.SettingsWritten))
	if res.HomeSet {
		ui.KV(os.Stdout, "home activity", "updated")
	}
	if len(res.Failed) > 0 {
		ui.KV(os.Stdout, "failed", "%d", len(res.Failed))
		for _, f := range res.Failed {
			ui.Bad("%s: %s", f.Target, f.Reason)
		}
	}
	if len(res.SkippedRoot) > 0 {
		ui.Blank()
		ui.Warn("%d item(s) need temporary root and were skipped:", len(res.SkippedRoot))
		ui.Note("%s", wrapList(res.SkippedRoot, 4))
		ui.Note("Next: `firebreak root -s %s --ghostlock-dir <built GhostLock dir>`, then re-run `firebreak apply -s %s --yes`.", env.Dev.Serial, env.Dev.Serial)
	}
	if res.NeedsReboot {
		if opts.Reboot {
			ui.Note("Temporary root (if any) is gone after the reboot. Run `firebreak verify -s %s`.", env.Dev.Serial)
		} else {
			ui.Warn("Reboot required to finish: temporary root drops and the new home screen takes over.")
			ui.Note("Reboot when ready (the 25 s flush wait has already passed), then run `firebreak verify -s %s`.", env.Dev.Serial)
		}
	}
	if len(res.Failed) > 0 {
		return res, fmt.Errorf("%d action(s) failed", len(res.Failed))
	}
	return res, nil
}

func applySettings(ctx context.Context, env *Env, plan *Plan, res *ApplyResult) {
	for _, c := range plan.Settings {
		if _, err := env.Dev.Shell(ctx, fmt.Sprintf("settings put %s %s %s", c.Namespace, c.Key, shellArg(c.Want))); err != nil {
			res.Failed = append(res.Failed, FailedItem{Target: c.FullKey(), Reason: err.Error()})
			ui.Bad("%s: %v", c.FullKey(), err)
			continue
		}
		got, err := env.Dev.Shell(ctx, fmt.Sprintf("settings get %s %s", c.Namespace, c.Key))
		got = strings.TrimSpace(got)
		if err != nil || got != c.Want {
			reason := fmt.Sprintf("read back %q, wanted %q", got, c.Want)
			if err != nil {
				reason = err.Error()
			}
			res.Failed = append(res.Failed, FailedItem{Target: c.FullKey(), Reason: reason})
			ui.Bad("%s: %s", c.FullKey(), reason)
			continue
		}
		res.SettingsWritten = append(res.SettingsWritten, c.FullKey())
		res.Changed = true
		ui.Good("%s = %s", c.FullKey(), c.Want)
	}
}

// shellArg safely encodes a setting value for `adb shell`.
func shellArg(v string) string {
	if v == "" {
		return "''"
	}
	safe := true
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-:/+", r)) {
			safe = false
			break
		}
	}
	if safe {
		return v
	}
	return adb.Quote(v)
}

func applyDebloat(ctx context.Context, env *Env, plan *Plan, res *ApplyResult) {
	if plan.RootLive {
		targets := append(append([]string{}, plan.Remove...), plan.RemoveRoot...)
		runRootUninstalls(ctx, env, targets, res)
		return
	}
	// Shell phase: non-protected packages only.
	for _, pkg := range plan.Remove {
		out, err := env.Dev.Shell(ctx, "pm uninstall --user 0 "+pkg)
		if err != nil {
			res.Failed = append(res.Failed, FailedItem{Target: pkg, Reason: err.Error()})
			ui.Bad("%s: %v", pkg, err)
			continue
		}
		if strings.Contains(out, "Success") {
			res.Removed = append(res.Removed, pkg)
			res.Changed = true
			ui.Good("%s uninstalled", pkg)
		} else {
			reason := strings.TrimSpace(out)
			if reason == "" {
				reason = "no output from pm uninstall"
			}
			res.Failed = append(res.Failed, FailedItem{Target: pkg, Reason: reason})
			ui.Bad("%s: %s", pkg, reason)
		}
	}
}

// rootScript builds one script for all root-only actions and parses the
// marked output. Marker lines start with "@@<kind> <arg>".
func runRootUninstalls(ctx context.Context, env *Env, packages []string, res *ApplyResult) {
	if len(packages) == 0 {
		return
	}
	var b strings.Builder
	b.WriteString("#!/system/bin/sh\n# generated by firebreak; temporary-root phase\n")
	for _, pkg := range packages {
		if !safePkg(pkg) {
			continue
		}
		fmt.Fprintf(&b, "echo '@@uninstall %s'\npm uninstall --user 0 %s 2>&1 | tail -1\n", pkg, pkg)
	}
	remote, err := pushScript(ctx, env.Dev, b.String())
	if err != nil {
		res.Failed = append(res.Failed, FailedItem{Target: "root script", Reason: err.Error()})
		ui.Bad("push root script: %v", err)
		return
	}
	defer removeRemote(ctx, env.Dev, remote, true)
	out, err := runRemoteScript(ctx, env.Dev, remote, true)
	if err != nil && strings.TrimSpace(out) == "" {
		res.Failed = append(res.Failed, FailedItem{Target: "root script", Reason: err.Error()})
		ui.Bad("run root script: %v", err)
		return
	}
	for _, step := range parseMarkers(out) {
		pkg := step.arg
		if outputOK(step.kind, step.result) {
			res.RootRemoved = append(res.RootRemoved, pkg)
			res.Changed = true
			ui.Good("%s uninstalled (root)", pkg)
		} else {
			res.Failed = append(res.Failed, FailedItem{Target: pkg, Reason: step.result})
			ui.Bad("%s: %s", pkg, step.result)
		}
	}
}

func applyComponents(ctx context.Context, env *Env, plan *Plan, res *ApplyResult) {
	if len(plan.CompPending) == 0 && len(plan.UserDisables) == 0 {
		return
	}
	if !plan.RootLive {
		return // reported as skipped by the caller
	}
	var b strings.Builder
	b.WriteString("#!/system/bin/sh\n# generated by firebreak; temporary-root phase\n")
	for _, comp := range plan.CompPending {
		if !profile.ComponentValid(comp) {
			continue
		}
		fmt.Fprintf(&b, "echo '@@component %s'\npm disable %s 2>&1 | tail -2\n", comp, comp)
	}
	for _, u := range plan.UserDisables {
		if !safePkg(u.Package) {
			continue
		}
		fmt.Fprintf(&b, "echo '@@userdisable %d %s'\npm disable-user --user %d %s 2>&1 | tail -2\n", u.User, u.Package, u.User, u.Package)
	}
	remote, err := pushScript(ctx, env.Dev, b.String())
	if err != nil {
		res.Failed = append(res.Failed, FailedItem{Target: "root script", Reason: err.Error()})
		ui.Bad("push root script: %v", err)
		return
	}
	defer removeRemote(ctx, env.Dev, remote, true)
	out, err := runRemoteScript(ctx, env.Dev, remote, true)
	if err != nil && strings.TrimSpace(out) == "" {
		res.Failed = append(res.Failed, FailedItem{Target: "root script", Reason: err.Error()})
		ui.Bad("run root script: %v", err)
		return
	}
	for _, step := range parseMarkers(out) {
		switch step.kind {
		case "component":
			if outputOK(step.kind, step.result) {
				res.ComponentsDone = append(res.ComponentsDone, step.arg)
				res.Changed = true
				ui.Good("component disabled: %s", step.arg)
			} else {
				res.Failed = append(res.Failed, FailedItem{Target: step.arg, Reason: step.result})
				ui.Bad("component %s: %s", step.arg, step.result)
			}
		case "userdisable":
			if outputOK(step.kind, step.result) {
				res.UserDisables = append(res.UserDisables, step.arg)
				res.Changed = true
				ui.Good("user disable: %s", step.arg)
			} else {
				res.Failed = append(res.Failed, FailedItem{Target: step.arg, Reason: step.result})
				ui.Bad("user disable %s: %s", step.arg, step.result)
			}
		}
	}
}

type markerStep struct {
	kind   string
	arg    string
	result string
}

// parseMarkers reads "@@kind args" markers and the output lines that follow
// them, stopping at the next marker.
func parseMarkers(out string) []markerStep {
	var steps []markerStep
	var cur *markerStep
	var buf []string
	flush := func() {
		if cur != nil {
			cur.result = strings.TrimSpace(strings.Join(buf, " "))
			steps = append(steps, *cur)
		}
		cur = nil
		buf = nil
	}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, "@@") {
			flush()
			rest := strings.TrimPrefix(line, "@@")
			kind, args, _ := strings.Cut(rest, " ")
			cur = &markerStep{kind: kind, arg: strings.TrimSpace(args)}
			continue
		}
		if cur != nil && strings.TrimSpace(line) != "" {
			buf = append(buf, strings.TrimSpace(line))
		}
	}
	flush()
	return steps
}

var failureWords = []string{
	"failure", "error", "exception", "not found", "cannot", "denied",
	"unknown package", "unknown component", "does not exist", "aborted", "illegal",
}

func outputOK(kind, out string) bool {
	low := strings.ToLower(out)
	for _, w := range failureWords {
		if strings.Contains(low, w) {
			return false
		}
	}
	switch kind {
	case "uninstall":
		return strings.Contains(out, "Success")
	case "userdisable", "component":
		return strings.TrimSpace(out) != ""
	}
	return strings.TrimSpace(out) != ""
}

// writeBackup stores the pre-change snapshot and the plan next to each other.
func writeBackup(dir string, prof *profile.Profile, st interface{ Save(string) error }, plan *Plan) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := st.Save(filepath.Join(dir, "state.json")); err != nil {
		return err
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "profile: %s\n", prof.ID)
	plan.Render(&buf)
	buf.WriteString("\nRollback hints:\n")
	for _, p := range append(append([]string{}, plan.Remove...), plan.RemoveRoot...) {
		fmt.Fprintf(&buf, "  cmd package install-existing --user 0 %s\n", p)
	}
	return os.WriteFile(filepath.Join(dir, "plan.txt"), buf.Bytes(), 0o600)
}
