// Package cli wires Firebreak's commands to the engine.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/keeeaaan/firebreak/internal/adb"
	"github.com/keeeaaan/firebreak/internal/device"
	"github.com/keeeaaan/firebreak/internal/engine"
	"github.com/keeeaaan/firebreak/internal/profile"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// Version is the Firebreak release. Release builds override it with -ldflags.
var (
	Version = "0.1.0"
	Commit  = "dev"
	Date    = "unknown"
)

const defaultProfile = "mantis-ns6711"

const usageText = `Firebreak — cut Fire OS loose from Amazon's telemetry.

USAGE
  firebreak <command> [flags]

COMMANDS
  devices                      List adb devices
  connect <ip[:port]>          adb connect to a Stick (default port 5555)
  scan                         Read-only snapshot of a device (use --json or -o FILE)
  plan                         Show exactly what apply would change (read-only)
  apply                        Apply the profile: settings, debloat, home (needs --yes)
  root                         Start a temporary-root session using your GhostLock build
  apps                         Install core apps (hub embedded; others from official URLs)
  twin                         Clone apps/data from one Stick to another (-s SRC -d DST)
  verify                       Check the live device against the profile (exit 1 on failure)
  profile [list|show <id>]     Inspect the embedded profile (or --profile-file PATH)
  version                      Print version information
  help [command]               Show this help, or flags for one command

COMMON FLAGS
  -s, --serial <serial|ip:port>   Target device (else ANDROID_SERIAL, or the only online device)
      --profile <id>              Embedded profile (default mantis-ns6711)
      --profile-file <path>       Custom profile JSON (overrides --profile)
      --no-color                  Disable ANSI colour (also NO_COLOR=1)

A SAFE ORDER OF OPERATIONS (Fire TV Stick 4K 1st gen, Fire OS 6.7.1.1)
  1. firebreak connect 192.168.1.50:5555
  2. firebreak scan  -s 192.168.1.50:5555 -o before.json
  3. firebreak plan  -s 192.168.1.50:5555                 # read the diff first
  4. firebreak apply -s 192.168.1.50:5555 --yes           # settings + shell-safe uninstalls
  5. firebreak apps  -s 192.168.1.50:5555 --yes           # hub, tvOS Launcher, Beeb, ...
  6. firebreak root  -s 192.168.1.50:5555 --ghostlock-dir ~/GhostLock/dist/ghostlock-mantis-*
  7. firebreak apply -s 192.168.1.50:5555 --yes           # protected sweep, Settings handler, home
  8. Reboot the Stick (the 25 s flush wait is built in), wait ~20 s
  9. firebreak verify -s 192.168.1.50:5555                # exit 0 = all checks pass

  Note: step 4 reboots nothing; the flush wait runs automatically after changes.

SAFETY MODEL
  • Dry-run by default. Only --yes changes anything.
  • Only profiles that match the device (model, codename, build, API) are applied.
  • core_keep packages (Alexa, account, remote, keyboard, Settings, WebView) are
    validated to never appear in the removal list.
  • Firebreak ships no exploit code. 'root' runs an upstream GhostLock checkout
    you built yourself and never touches preloader/LK/downgrade paths.
  • Every --yes run writes a snapshot (state.json + plan.txt) first.
  • Package changes are followed by sync + a 25 s flush wait; rebooting sooner
    can make Fire OS resurrect packages.

Docs, source and safety notes: https://github.com/keeeaaan/firebreak
`

// cmdErr carries an exit code alongside an error.
type cmdErr struct {
	code int
	err  error
}

func (e *cmdErr) Error() string { return e.err.Error() }
func (e *cmdErr) Unwrap() error { return e.err }

func usageErr(format string, a ...any) error {
	return &cmdErr{code: 2, err: fmt.Errorf(format, a...)}
}

// Main runs the CLI and returns the process exit code.
func Main(args []string) int {
	if len(args) == 0 {
		ui.Banner()
		fmt.Fprintln(os.Stdout, strings.TrimRight(usageText, "\n"))
		return 0
	}
	// Global --no-color may appear anywhere before the subcommand.
	filtered := args[:0:0]
	for _, a := range args {
		if a == "--no-color" {
			ui.Color = false
			continue
		}
		filtered = append(filtered, a)
	}
	args = filtered

	cmd, rest := args[0], args[1:]
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "help", "-h", "--help":
		err = cmdHelp(rest)
	case "version", "--version", "-v":
		fmt.Fprintf(os.Stdout, "firebreak %s (commit %s, built %s)\n", Version, Commit, Date)
	case "devices":
		err = cmdDevices(ctx, rest)
	case "connect":
		err = cmdConnect(ctx, rest)
	case "scan":
		err = cmdScan(ctx, rest)
	case "plan":
		err = cmdPlan(ctx, rest)
	case "apply":
		err = cmdApply(ctx, rest)
	case "root":
		err = cmdRoot(ctx, rest)
	case "apps":
		err = cmdApps(ctx, rest)
	case "twin":
		err = cmdTwin(ctx, rest)
	case "verify":
		err = cmdVerify(ctx, rest)
	case "profile", "profiles":
		err = cmdProfile(rest)
	default:
		err = usageErr("unknown command %q — run `firebreak help`", cmd)
	}
	if err == nil {
		return 0
	}
	if errors.Is(err, context.Canceled) {
		ui.Blank()
		ui.Warn("Interrupted.")
		return 130
	}
	var ce *cmdErr
	if errors.As(err, &ce) {
		fmt.Fprintln(os.Stderr, ui.Red("error: "+ce.err.Error()))
		return ce.code
	}
	fmt.Fprintln(os.Stderr, ui.Red("error: "+err.Error()))
	return 1
}

// common bundles the shared flags.
type common struct {
	serial      string
	profileID   string
	profileFile string
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.serial, "s", "", "target device serial or ip:port")
	fs.StringVar(&c.serial, "serial", "", "target device serial or ip:port")
	fs.StringVar(&c.profileID, "profile", defaultProfile, "embedded profile id")
	fs.StringVar(&c.profileFile, "profile-file", "", "path to a custom profile JSON")
}

func (c *common) loadProfile() (*profile.Profile, error) {
	if c.profileFile != "" {
		return profile.Load(c.profileFile)
	}
	return profile.Load(c.profileID)
}

// resolveSerial picks the target serial: flag, env, or the only online device.
func resolveSerial(ctx context.Context, flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("ANDROID_SERIAL"); env != "" {
		return env, nil
	}
	if !adb.Available() {
		return "", usageErr("adb was not found on PATH — install Android platform-tools first")
	}
	entries, err := adb.List(ctx)
	if err != nil {
		return "", err
	}
	var online []string
	for _, e := range entries {
		if e.State == "device" {
			online = append(online, e.Serial)
		}
	}
	switch len(online) {
	case 0:
		return "", fmt.Errorf("no device is online — connect one first: firebreak connect <ip>:5555")
	case 1:
		return online[0], nil
	default:
		return "", fmt.Errorf("multiple devices are online (%s) — choose one with -s <serial>", strings.Join(online, ", "))
	}
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("firebreak "+name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

// parse parses flags and rejects stray positional arguments.
func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return &cmdErr{code: 0, err: errors.New("")}
		}
		return &cmdErr{code: 2, err: err}
	}
	if fs.NArg() > 0 {
		return usageErr("unexpected argument %q — run `firebreak help %s`", fs.Arg(0), fs.Name())
	}
	return nil
}

// setup loads the profile and resolves the target, then returns an engine Env.
func setup(ctx context.Context, c *common) (*engine.Env, error) {
	if !adb.Available() {
		return nil, usageErr("adb was not found on PATH — install Android platform-tools first")
	}
	prof, err := c.loadProfile()
	if err != nil {
		return nil, err
	}
	serial, err := resolveSerial(ctx, c.serial)
	if err != nil {
		return nil, err
	}
	c.serial = serial
	return &engine.Env{Dev: &adb.Device{Serial: serial}, Prof: prof}, nil
}

func cmdHelp(rest []string) error {
	if len(rest) == 0 {
		ui.Banner()
		fmt.Fprintln(os.Stdout, strings.TrimRight(usageText, "\n"))
		return nil
	}
	// Re-run the subcommand with -h so flag defaults print.
	fs := newFlagSet(rest[0])
	var c common
	switch rest[0] {
	case "scan":
		c.register(fs)
		fs.String("o", "", "write state JSON to file")
		fs.Bool("json", false, "print state JSON to stdout")
		fs.Bool("quiet", false, "suppress progress notes")
	case "plan":
		c.register(fs)
		fs.Bool("json", false, "print the plan as JSON")
	case "apply":
		c.register(fs)
		fs.Bool("yes", false, "actually apply (default is dry-run)")
		fs.String("phases", "settings,debloat,components,home", "comma-separated phases")
		fs.Duration("flush-wait", engine.DefaultFlushWait, "wait after package changes before rebooting")
		fs.Bool("reboot", false, "reboot after applying and opening reboot")
		fs.String("backup-dir", "", "directory for the pre-change snapshot")
		fs.Bool("no-backup", false, "skip the snapshot")
	case "verify":
		c.register(fs)
		fs.Bool("json", false, "print the report as JSON")
		fs.Bool("quiet", false, "suppress the live scan line")
	case "root":
		c.register(fs)
		fs.String("ghostlock-dir", "", "your built GhostLock directory containing root.sh")
		fs.Duration("timeout", 10*time.Minute, "overall budget for root.sh")
		fs.Duration("wait", 60*time.Second, "how long to poll for uid 0 afterwards")
	case "apps":
		c.register(fs)
		fs.Bool("yes", false, "actually install (default is dry-run)")
		fs.Bool("optional", false, "also include optional and suggested apps")
		fs.String("only", "", "comma-separated package names to install")
		fs.Bool("reinstall", false, "reinstall even if already present")
	case "twin":
		fs.String("s", "", "source device (required)")
		fs.String("d", "", "target device (required)")
		fs.Bool("yes", false, "actually apply (default is dry-run)")
		fs.Bool("no-apps", false, "do not copy apps")
		fs.String("exclude", "", "comma-separated packages to never copy")
		fs.String("data", "", "comma-separated packages whose app data to migrate (needs root on both)")
		fs.Bool("reboot", false, "reboot both Sticks afterwards")
		fs.Duration("flush-wait", engine.DefaultFlushWait, "wait after package changes before rebooting")
		fs.String("backup-dir", "", "directory for snapshots and target pre-restore data")
		fs.String("profile", defaultProfile, "profile id")
	case "profile":
		fs.String("profile-file", "", "path to a custom profile JSON")
	default:
		return usageErr("no help for %q", rest[0])
	}
	fs.Usage()
	return nil
}

func cmdDevices(ctx context.Context, args []string) error {
	if !adb.Available() {
		return usageErr("adb was not found on PATH — install Android platform-tools first")
	}
	entries, err := adb.List(ctx)
	if err != nil {
		return err
	}
	headers := [][2]string{{"SERIAL", "STATE  MODEL"}}
	for _, e := range entries {
		label := e.State
		if m := e.Fields["model"]; m != "" {
			label += "  " + m
		}
		headers = append(headers, [2]string{e.Serial, label})
	}
	fmt.Fprintln(os.Stdout)
	ui.Table(headers)
	if len(entries) == 0 {
		ui.Note("no devices — try `firebreak connect <ip>:5555` (enable ADB debugging on the Stick first)")
	}
	fmt.Fprintln(os.Stdout)
	return nil
}

func cmdConnect(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return usageErr("usage: firebreak connect <ip[:port]>")
	}
	addr := args[0]
	if !strings.Contains(addr, ":") {
		addr += ":5555"
	}
	out, err := adb.Connect(ctx, addr)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(out), "failed") || strings.Contains(strings.ToLower(out), "unable") {
		return fmt.Errorf("adb connect: %s", out)
	}
	ui.Good("%s", out)
	return nil
}

func cmdScan(ctx context.Context, args []string) error {
	fs := newFlagSet("scan")
	var c common
	c.register(fs)
	out := fs.String("o", "", "write state JSON to file")
	asJSON := fs.Bool("json", false, "print state JSON to stdout")
	quiet := fs.Bool("quiet", false, "suppress progress notes")
	if err := parse(fs, args); err != nil {
		return err
	}
	env, err := setup(ctx, &c)
	if err != nil {
		return err
	}
	logf := func(s string) { ui.NoteTo(os.Stderr, "%s…", s) }
	if *quiet {
		logf = nil
	}
	st, err := engine.Scan(ctx, env, logf)
	if err != nil {
		return err
	}
	if *out != "" {
		if err := st.Save(*out); err != nil {
			return err
		}
		if !*asJSON {
			ui.Good("state written to %s", *out)
		}
	}
	if *asJSON {
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Fprintln(os.Stdout, string(b))
		return nil
	}
	if *quiet {
		return nil
	}
	ui.Blank()
	ui.Section("Device")
	ui.KV(os.Stdout, "serial", "%s", st.Serial)
	ui.KV(os.Stdout, "model", "%s · %s · %s (%s)", st.Model, st.Device, st.ProductName, st.ABI)
	ui.KV(os.Stdout, "build", "%s", st.BuildLabel())
	ui.KV(os.Stdout, "fingerprint", "%s", st.BuildFingerprint)
	ui.KV(os.Stdout, "android", "%s (API %s) · kernel %s", st.AndroidRelease, st.SDK, st.Kernel)
	ui.KV(os.Stdout, "temp root", "%s", yesNo(st.Root))
	ui.KV(os.Stdout, "packages", "%d enabled · %d disabled · %d Amazon enabled", len(st.Enabled), len(st.Disabled), len(st.AmazonEnabled))
	ui.KV(os.Stdout, "third-party apps", "%d", len(st.ThirdParty))
	ui.KV(os.Stdout, "home", "%s", orDash(st.HomeActivity))
	ui.KV(os.Stdout, "settings", "%s", orDash(st.SettingsActivity))
	ui.KV(os.Stdout, "profile match", "%s", matchWord(env, st))
	ui.Blank()
	return nil
}

func cmdPlan(ctx context.Context, args []string) error {
	fs := newFlagSet("plan")
	var c common
	c.register(fs)
	asJSON := fs.Bool("json", false, "print the plan as JSON")
	if err := parse(fs, args); err != nil {
		return err
	}
	env, err := setup(ctx, &c)
	if err != nil {
		return err
	}
	st, err := engine.Scan(ctx, env, func(s string) { ui.NoteTo(os.Stderr, "%s…", s) })
	if err != nil {
		return err
	}
	plan, err := engine.BuildPlan(ctx, env.Dev, env.Prof, st)
	if err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(plan, "", "  ")
		fmt.Fprintln(os.Stdout, string(b))
		return nil
	}
	ui.Blank()
	ui.Section("Firebreak plan")
	plan.Render(os.Stdout)
	ui.Blank()
	return nil
}

func cmdApply(ctx context.Context, args []string) error {
	fs := newFlagSet("apply")
	var c common
	c.register(fs)
	yes := fs.Bool("yes", false, "actually apply (default is dry-run)")
	phases := fs.String("phases", "settings,debloat,components,home", "comma-separated phases")
	flushWait := fs.Duration("flush-wait", engine.DefaultFlushWait, "wait after package changes before rebooting")
	reboot := fs.Bool("reboot", false, "reboot after applying")
	backupDir := fs.String("backup-dir", "", "directory for the pre-change snapshot")
	noBackup := fs.Bool("no-backup", false, "skip the snapshot")
	if err := parse(fs, args); err != nil {
		return err
	}
	var phaseList []string
	for _, p := range strings.Split(*phases, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		switch p {
		case "settings", "debloat", "components", "home":
			phaseList = append(phaseList, p)
		default:
			return usageErr("unknown phase %q (choose from settings, debloat, components, home)", p)
		}
	}
	env, err := setup(ctx, &c)
	if err != nil {
		return err
	}
	ui.Blank()
	ui.Section("Firebreak apply")
	ui.Note("profile %s · phases: %s", env.Prof.ID, strings.Join(phaseList, ", "))
	res, err := engine.Apply(ctx, env, engine.ApplyOptions{
		Yes: *yes, FlushWait: *flushWait, Reboot: *reboot, BackupDir: *backupDir, NoBackup: *noBackup, Phases: phaseList,
	})
	if errors.Is(err, engine.ErrDryRun) {
		ui.Blank()
		ui.Info("Dry run: nothing was changed.")
		ui.Note("Re-run with --yes to apply the plan above.")
		return nil
	}
	if err != nil {
		return err
	}
	_ = res
	return nil
}

func cmdRoot(ctx context.Context, args []string) error {
	fs := newFlagSet("root")
	var c common
	c.register(fs)
	dir := fs.String("ghostlock-dir", "", "your built GhostLock directory containing root.sh")
	timeout := fs.Duration("timeout", 10*time.Minute, "overall budget for root.sh")
	wait := fs.Duration("wait", 60*time.Second, "how long to poll for uid 0 afterwards")
	if err := parse(fs, args); err != nil {
		return err
	}
	env, err := setup(ctx, &c)
	if err != nil {
		return err
	}
	ui.Blank()
	return engine.Root(ctx, env, engine.RootOptions{GhostlockDir: *dir, Timeout: *timeout, Wait: *wait})
}

func cmdApps(ctx context.Context, args []string) error {
	fs := newFlagSet("apps")
	var c common
	c.register(fs)
	yes := fs.Bool("yes", false, "actually install (default is dry-run)")
	optional := fs.Bool("optional", false, "also include optional and suggested apps")
	only := fs.String("only", "", "comma-separated package names to install")
	reinstall := fs.Bool("reinstall", false, "reinstall even if already present")
	if err := parse(fs, args); err != nil {
		return err
	}
	env, err := setup(ctx, &c)
	if err != nil {
		return err
	}
	ui.Blank()
	ui.Section("Firebreak apps")
	res, err := engine.InstallApps(ctx, env, engine.AppsOptions{
		Yes: *yes, Optional: *optional, Only: splitCSV(*only), Reinstall: *reinstall,
	})
	if errors.Is(err, engine.ErrDryRun) {
		ui.Blank()
		ui.Info("Dry run: nothing was installed.")
		ui.Note("Re-run with --yes to install the apps above.")
		return nil
	}
	if err != nil {
		return err
	}
	_ = res
	return nil
}

func cmdTwin(ctx context.Context, args []string) error {
	fs := newFlagSet("twin")
	src := fs.String("s", "", "source device (required)")
	dst := fs.String("d", "", "target device (required)")
	yes := fs.Bool("yes", false, "actually apply (default is dry-run)")
	noApps := fs.Bool("no-apps", false, "do not copy apps")
	exclude := fs.String("exclude", "", "comma-separated packages to never copy")
	data := fs.String("data", "", "comma-separated packages whose app data to migrate (needs root on both)")
	reboot := fs.Bool("reboot", false, "reboot both Sticks afterwards")
	flushWait := fs.Duration("flush-wait", engine.DefaultFlushWait, "wait after package changes before rebooting")
	backupDir := fs.String("backup-dir", "", "directory for snapshots and target pre-restore data")
	profID := fs.String("profile", defaultProfile, "profile id")
	profFile := fs.String("profile-file", "", "path to a custom profile JSON")
	if err := parse(fs, args); err != nil {
		return err
	}
	// Allow flags after the two device arguments: `twin SRC DST [flags]`.
	if fs.NArg() == 2 && *src == "" && *dst == "" {
		*src, *dst = fs.Arg(0), fs.Arg(1)
	} else if fs.NArg() != 0 {
		return usageErr("usage: firebreak twin -s <source> -d <target> [flags]")
	}
	if *src == "" || *dst == "" {
		return usageErr("twin needs both devices: firebreak twin -s <source> -d <target> [flags]")
	}
	var prof *profile.Profile
	var err error
	if *profFile != "" {
		prof, err = profile.Load(*profFile)
	} else {
		prof, err = profile.Load(*profID)
	}
	if err != nil {
		return err
	}
	if !adb.Available() {
		return usageErr("adb was not found on PATH — install Android platform-tools first")
	}
	ui.Blank()
	ui.Section("Firebreak twin")
	ui.Note("copies missing apps (APKs pulled from the source) and, with --data, app state via temporary root")
	res, err := engine.Twin(ctx,
		&adb.Device{Serial: *src}, &adb.Device{Serial: *dst}, prof,
		engine.TwinOptions{
			CopyApps: !*noApps, Exclude: splitCSV(*exclude), Data: splitCSV(*data),
			Reboot: *reboot, FlushWait: *flushWait, BackupDir: *backupDir, Yes: *yes,
		})
	if errors.Is(err, engine.ErrDryRun) {
		ui.Blank()
		ui.Info("Dry run: nothing was changed.")
		ui.Note("Re-run with --yes to twin the target onto the source.")
		return nil
	}
	if err != nil {
		return err
	}
	_ = res
	return nil
}

func cmdVerify(ctx context.Context, args []string) error {
	fs := newFlagSet("verify")
	var c common
	c.register(fs)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	quiet := fs.Bool("quiet", false, "suppress the live scan line")
	if err := parse(fs, args); err != nil {
		return err
	}
	env, err := setup(ctx, &c)
	if err != nil {
		return err
	}
	logf := func(s string) { ui.NoteTo(os.Stderr, "%s…", s) }
	if *quiet {
		logf = nil
	}
	checks, st, err := engine.Verify(ctx, env, logf)
	if err != nil {
		return err
	}
	pass, warn, fail := countChecks(checks)
	if *asJSON {
		out := map[string]any{
			"device": map[string]any{
				"serial": st.Serial, "model": st.Model, "device": st.Device, "build": st.BuildDisplay,
				"incremental": st.BuildIncremental, "sdk": st.SDK, "root": st.Root,
				"amazon_enabled": len(st.AmazonEnabled), "third_party": len(st.ThirdParty),
			},
			"profile": env.Prof.ID,
			"checks":  checks,
			"pass":    pass, "warn": warn, "fail": fail, "ok": fail == 0,
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(os.Stdout, string(b))
		if fail > 0 {
			return &cmdErr{code: 1, err: fmt.Errorf("%d check(s) failed", fail)}
		}
		return nil
	}
	ui.Blank()
	ui.Section("Firebreak verify")
	ui.KV(os.Stdout, "device", "%s · %s (%s)", st.Serial, st.Model, st.BuildLabel())
	ui.KV(os.Stdout, "profile", "%s", env.Prof.ID)
	ui.Blank()
	engine.RenderChecks(os.Stdout, checks)
	ui.Blank()
	if fail > 0 {
		fmt.Fprintf(os.Stdout, "  %s  %s\n", ui.Red(ui.Bold("FAIL")), fmt.Sprintf("%d passed · %d warnings · %d failed", pass, warn, fail))
		return &cmdErr{code: 1, err: fmt.Errorf("%d check(s) failed — see the report above", fail)}
	}
	fmt.Fprintf(os.Stdout, "  %s  %s\n", ui.Green(ui.Bold("PASS")), fmt.Sprintf("%d passed · %d warnings · %d failed", pass, warn, fail))
	ui.Blank()
	return nil
}

func countChecks(checks []engine.Check) (pass, warn, fail int) {
	for _, c := range checks {
		switch {
		case !c.OK:
			fail++
		case c.Warn:
			warn++
		default:
			pass++
		}
	}
	return
}

func cmdProfile(args []string) error {
	fs := newFlagSet("profile")
	profFile := fs.String("profile-file", "", "path to a custom profile JSON")
	if err := fs.Parse(args); err != nil {
		return usageErr("%v", err)
	}
	rest := fs.Args()
	action := "show"
	id := defaultProfile
	if len(rest) > 0 {
		action = rest[0]
	}
	if action == "show" && len(rest) > 1 {
		id = rest[1]
	}
	if len(rest) > 2 {
		return usageErr("usage: firebreak profile [list | show <id>]")
	}
	switch action {
	case "list":
		ui.Section("Embedded profiles")
		for _, pid := range profile.List() {
			p, err := profile.Load(pid)
			if err != nil {
				continue
			}
			ui.Info("%s — %s", pid, p.Name)
			ui.Note("%s · removes %d packages · expects ≤ %d Amazon enabled", p.MatchSummary(), len(p.Remove), p.Expect.AmazonEnabledMax)
		}
		return nil
	case "show":
		var p *profile.Profile
		var err error
		if *profFile != "" {
			p, err = profile.Load(*profFile)
		} else {
			p, err = profile.Load(id)
		}
		if err != nil {
			return err
		}
		ui.Blank()
		ui.Section(p.Name)
		ui.KV(os.Stdout, "id", "%s", p.ID)
		ui.KV(os.Stdout, "description", "%s", p.Description)
		ui.KV(os.Stdout, "match", "%s", p.MatchSummary())
		ui.KV(os.Stdout, "remove", "%d packages (%d need temporary root)", len(p.Remove), len(p.Protected))
		ui.KV(os.Stdout, "core_keep", "%d packages enforced never to be removed", len(p.CoreKeep))
		ui.KV(os.Stdout, "settings", "%d privacy settings", len(p.Settings))
		ui.KV(os.Stdout, "amazon ceiling", "≤ %d enabled after apply (currently: %s)", p.Expect.AmazonEnabledMax, orDash(p.Expect.Note))
		if p.HomeActivity != "" {
			ui.KV(os.Stdout, "home", "%s", p.HomeActivity)
		}
		if p.SettingsActivity != "" {
			ui.KV(os.Stdout, "settings hub", "%s", p.SettingsActivity)
		}
		ui.Blank()
		ui.Section("Settings written")
		for _, s := range p.Settings {
			ui.Info("%s/%s = %s", s.Namespace, s.Key, s.Value)
		}
		ui.Blank()
		ui.Section("Core apps")
		for _, a := range p.CoreApps {
			tag := "required"
			if !a.Required {
				tag = "optional"
			}
			src := a.URL
			if a.Bundled {
				src = "bundled"
			}
			ui.Info("%s — %s (%s, %s)", a.Name, a.Package, a.Version, tag)
			if src != "" {
				ui.Note("%s", src)
			}
		}
		if len(p.Notes) > 0 {
			ui.Blank()
			ui.Section("Notes")
			for _, n := range p.Notes {
				ui.Note("%s", n)
			}
		}
		ui.Blank()
		return nil
	default:
		return usageErr("usage: firebreak profile [list | show <id>]")
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func matchWord(env *engine.Env, st *device.State) string {
	if err := env.Prof.Matches(st.Facts()); err != nil {
		return "NO — " + err.Error()
	}
	return "yes"
}
