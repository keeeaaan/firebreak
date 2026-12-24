// Package device reads a Fire TV device's live state over ADB. Everything in
// here is read-only; nothing is written, installed or uninstalled.
package device

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/keeeaaan/firebreak/internal/adb"
	"github.com/keeeaaan/firebreak/internal/profile"
)

// App is one package as reported by dumpsys.
type App struct {
	Package     string `json:"package"`
	VersionName string `json:"version_name,omitempty"`
	VersionCode string `json:"version_code,omitempty"`
	UserID      int    `json:"user_id,omitempty"`
	CodePath    string `json:"code_path,omitempty"`
}

// State is a point-in-time snapshot of everything Firebreak cares about.
type State struct {
	ScannedAt        string            `json:"scanned_at"`
	Serial           string            `json:"serial,omitempty"`
	Model            string            `json:"model"`
	Device           string            `json:"device"`
	ProductName      string            `json:"product_name,omitempty"`
	BuildDisplay     string            `json:"build_display"`
	BuildIncremental string            `json:"build_incremental,omitempty"`
	BuildNumber      string            `json:"build_number,omitempty"`
	BuildFingerprint string            `json:"build_fingerprint"`
	AndroidRelease   string            `json:"android_release"`
	SDK              string            `json:"sdk"`
	Kernel           string            `json:"kernel"`
	ABI              string            `json:"abi"`
	Root             bool              `json:"root"`
	AdbEnabled       string            `json:"adb_enabled,omitempty"`
	AdbTcpPort       string            `json:"adb_tcp_port,omitempty"`
	Enabled          []string          `json:"enabled"`
	Disabled         []string          `json:"disabled"`
	ThirdParty       []App             `json:"third_party"`
	AmazonEnabled    []string          `json:"amazon_enabled"`
	Settings         map[string]string `json:"settings"`
	SettingsActivity string            `json:"settings_activity,omitempty"`
	HomeActivity     string            `json:"home_activity,omitempty"`
}

// BuildLabel is a friendly "display / number" build string.
func (s *State) BuildLabel() string {
	if s.BuildNumber != "" {
		return s.BuildDisplay + " / " + s.BuildNumber
	}
	return s.BuildDisplay + " / " + s.BuildIncremental
}

// Facts returns the fields a profile matches against.
func (s *State) Facts() profile.Facts {
	return profile.Facts{
		Model: s.Model, Device: s.Device, BuildDisplay: s.BuildDisplay,
		BuildIncremental: s.BuildIncremental, SDK: s.SDK, Fingerprint: s.BuildFingerprint,
	}
}

// EnabledSet returns the set of enabled packages.
func (s *State) EnabledSet() map[string]bool {
	m := make(map[string]bool, len(s.Enabled))
	for _, p := range s.Enabled {
		m[p] = true
	}
	return m
}

// PresentSet returns enabled + disabled packages (i.e. installed for some user).
func (s *State) PresentSet() map[string]bool {
	m := s.EnabledSet()
	for _, p := range s.Disabled {
		m[p] = true
	}
	return m
}

// Present reports whether pkg is enabled or disabled.
func (s *State) Present(pkg string) bool {
	for _, p := range s.Enabled {
		if p == pkg {
			return true
		}
	}
	for _, p := range s.Disabled {
		if p == pkg {
			return true
		}
	}
	return false
}

// SettingKey builds the map key for a setting.
func SettingKey(namespace, key string) string { return namespace + "/" + key }

// Finding is one problem found while scanning settings.
type Finding struct{ Setting, Want, Got string }

var (
	reVersionCode = regexp.MustCompile(`versionCode=(\d+)`)
	reUserID      = regexp.MustCompile(`userId=(\d+)`)
	rePackageLine = regexp.MustCompile(`Package \[([^\]]+)\]`)
)

// Scan reads device facts. keys lists the settings to read (from the profile).
// log, if non-nil, receives short progress messages.
func Scan(ctx context.Context, dev *adb.Device, settings []profile.Setting, log func(string)) (*State, error) {
	note := func(s string) {
		if log != nil {
			log(s)
		}
	}
	st := &State{
		ScannedAt: time.Now().UTC().Format(time.RFC3339),
		Serial:    dev.Serial,
		Settings:  map[string]string{},
	}

	note("reading system properties")
	props, err := dev.Shell(ctx, "getprop")
	if err != nil {
		return nil, fmt.Errorf("device not reachable: %w", err)
	}
	p := parseGetprop(props)
	st.Model = p["ro.product.model"]
	st.Device = p["ro.product.device"]
	st.ProductName = p["ro.product.name"]
	st.BuildDisplay = p["ro.build.display.id"]
	st.BuildIncremental = p["ro.build.version.incremental"]
	st.BuildFingerprint = p["ro.build.fingerprint"]
	st.BuildNumber = buildNumberFromFingerprint(st.BuildFingerprint)
	st.AndroidRelease = p["ro.build.version.release"]
	st.SDK = p["ro.build.version.sdk"]
	st.ABI = p["ro.product.cpu.abi"]
	st.AdbTcpPort = p["service.adb.tcp.port"]
	if st.AdbTcpPort == "" {
		st.AdbTcpPort = p["persist.adb.tcp.port"]
	}
	if st.Model == "" && st.SDK == "" {
		return nil, fmt.Errorf("device returned no system properties — is it in ADB authorising state?")
	}
	if k, err := dev.Shell(ctx, "uname -r"); err == nil {
		st.Kernel = strings.TrimSpace(strings.Split(k, "\n")[0])
	}

	note("listing packages")
	enabled, err := listPackages(ctx, dev, "-e")
	if err != nil {
		return nil, err
	}
	disabled, err := listPackages(ctx, dev, "-d")
	if err != nil {
		return nil, err
	}
	thirdParty, err := listPackages(ctx, dev, "-3")
	if err != nil {
		return nil, err
	}
	st.Enabled, st.Disabled = enabled, disabled
	for _, pkg := range enabled {
		if strings.HasPrefix(pkg, "com.amazon.") {
			st.AmazonEnabled = append(st.AmazonEnabled, pkg)
		}
	}
	disabledSet := make(map[string]bool, len(disabled))
	for _, p := range disabled {
		disabledSet[p] = true
	}

	note("reading package metadata")
	if dump, err := dev.Shell(ctx, "dumpsys package"); err == nil {
		info := parseDumpsysPackages(dump)
		for _, pkg := range thirdParty {
			a := info[pkg]
			a.Package = pkg
			st.ThirdParty = append(st.ThirdParty, a)
		}
		sort.Slice(st.ThirdParty, func(i, j int) bool { return st.ThirdParty[i].Package < st.ThirdParty[j].Package })
	} else {
		for _, pkg := range thirdParty {
			st.ThirdParty = append(st.ThirdParty, App{Package: pkg})
		}
	}
	_ = disabledSet

	note("reading settings")
	var script strings.Builder
	for _, s := range settings {
		fmt.Fprintf(&script, "echo '@@%s/%s'; settings get %s %s\n", s.Namespace, s.Key, s.Namespace, s.Key)
	}
	if script.Len() > 0 {
		if out, err := dev.Shell(ctx, script.String()); err == nil {
			cur := ""
			for _, line := range strings.Split(out, "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "@@") {
					cur = strings.TrimPrefix(line, "@@")
					continue
				}
				if cur == "" {
					continue
				}
				if line == "null" {
					line = ""
				}
				st.Settings[cur] = line
				cur = ""
			}
		}
	}
	if out, err := dev.Shell(ctx, "settings get global adb_enabled"); err == nil {
		st.AdbEnabled = strings.TrimSpace(out)
	}

	note("resolving Settings and Home activities")
	st.SettingsActivity = resolveActivity(ctx, dev, "-a android.settings.SETTINGS")
	st.HomeActivity = resolveActivity(ctx, dev, "-a android.intent.action.MAIN -c android.intent.category.HOME")

	st.Root = HasRoot(ctx, dev)
	return st, nil
}

// HasRoot reports whether a uid-0 shell is currently available.
func HasRoot(ctx context.Context, dev *adb.Device) bool {
	out, err := dev.Shell(ctx, "su -c id 2>&1 | head -1")
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(out), "uid=0")
}

var reComponent = regexp.MustCompile(`^[A-Za-z0-9_]+(\.[A-Za-z0-9_]+)+/[A-Za-z0-9_.$]+$`)

// resolveActivity returns the brief component name for an intent. The toybox
// `tail -1` on Fire OS 6 is unreliable, so the output is parsed in Go: take
// the last line that looks like package/.Class.
func resolveActivity(ctx context.Context, dev *adb.Device, intent string) string {
	out, err := dev.Shell(ctx, "cmd package resolve-activity --brief "+intent+" 2>/dev/null")
	if err != nil {
		return ""
	}
	best := ""
	for _, raw := range strings.Split(out, "\n") {
		l := strings.TrimSpace(raw)
		if reComponent.MatchString(l) {
			best = l
		}
	}
	return best
}

// buildNumberFromFingerprint extracts the build number (e.g. 5908N) from
// "brand/device/device:release/buildId/buildNumber:type/tags".
func buildNumberFromFingerprint(fp string) string {
	parts := strings.Split(fp, ":")
	if len(parts) < 3 {
		return ""
	}
	segs := strings.Split(parts[1], "/")
	if len(segs) == 3 {
		return segs[2]
	}
	return ""
}

func parseGetprop(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		end := strings.Index(line, "]: [")
		if end < 0 {
			continue
		}
		k := line[1:end]
		v := line[end+4:]
		v = strings.TrimSuffix(v, "]")
		m[k] = v
	}
	return m
}

func listPackages(ctx context.Context, dev *adb.Device, flag string) ([]string, error) {
	out, err := dev.Shell(ctx, "pm list packages "+flag)
	if err != nil {
		return nil, fmt.Errorf("pm list packages %s: %w", flag, err)
	}
	var pkgs []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		pkgs = append(pkgs, strings.TrimPrefix(line, "package:"))
	}
	sort.Strings(pkgs)
	return pkgs, nil
}

// parseDumpsysPackages extracts per-package metadata from `dumpsys package`.
// The first occurrence of each package wins (later sections repeat hidden
// system packages).
func parseDumpsysPackages(out string) map[string]App {
	res := map[string]App{}
	var cur *App
	duplicate := false
	flush := func() {
		if cur != nil && !duplicate {
			if _, exists := res[cur.Package]; !exists {
				res[cur.Package] = *cur
			}
		}
		cur = nil
	}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		if m := rePackageLine.FindStringSubmatch(line); m != nil && strings.HasPrefix(strings.TrimSpace(line), "Package [") {
			flush()
			cur = &App{Package: m[1]}
			duplicate = false
			continue
		}
		if cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		// A non-indented line ends the package block.
		if line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "userId="):
			if m := reUserID.FindStringSubmatch(trimmed); m != nil && cur.UserID == 0 {
				cur.UserID, _ = strconv.Atoi(m[1])
			}
		case strings.HasPrefix(trimmed, "codePath="):
			if cur.CodePath == "" {
				cur.CodePath = strings.TrimPrefix(trimmed, "codePath=")
			}
		case strings.HasPrefix(trimmed, "versionCode="):
			if m := reVersionCode.FindStringSubmatch(trimmed); m != nil && cur.VersionCode == "" {
				cur.VersionCode = m[1]
			}
		case strings.HasPrefix(trimmed, "versionName="):
			if cur.VersionName == "" {
				cur.VersionName = strings.TrimPrefix(trimmed, "versionName=")
			}
		}
	}
	flush()
	return res
}

// Save writes the state snapshot as JSON.
func (s *State) Save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o600)
}

// LoadState reads a snapshot written by Save.
func LoadState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &s, nil
}
