package engine

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/keeeaaan/firebreak/internal/adb"
	"github.com/keeeaaan/firebreak/internal/device"
	"github.com/keeeaaan/firebreak/internal/profile"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// SettingChange is a setting whose live value differs from the profile.
type SettingChange struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key"`
	Want      string `json:"want"`
	Have      string `json:"have"`
}

// FullKey is the namespace/key identifier.
func (c SettingChange) FullKey() string { return c.Namespace + "/" + c.Key }

// Plan is the read-only diff between a live device and a profile.
type Plan struct {
	State        *device.State         `json:"state,omitempty"`
	Compatible   bool                  `json:"compatible"`
	CompatWhy    []string              `json:"compat_issues,omitempty"`
	Remove       []string              `json:"remove,omitempty"`      // non-protected packages still present (uninstall as shell)
	RemoveRoot   []string              `json:"remove_root,omitempty"` // protected packages still present (need live root)
	AlreadyGone  int                   `json:"already_gone"`
	Settings     []SettingChange       `json:"settings,omitempty"`
	AppsMissing  []profile.App         `json:"apps_missing,omitempty"`     // required core apps not installed
	Optional     []profile.App         `json:"optional_missing,omitempty"` // optional/suggested apps not installed (informational)
	HomeChange   string                `json:"home_change,omitempty"`      // desired home activity when it differs
	CompPending  []string              `json:"components_pending,omitempty"`
	UserDisables []profile.UserDisable `json:"user_disables_pending,omitempty"`
	RootLive     bool                  `json:"root_live"`

	// Display-only context carried from the profile.
	ProfileLabel string `json:"-"`
	SettingCount int    `json:"setting_count"`
	HomeActivity string `json:"home_activity,omitempty"`
}

// Empty reports whether the device already matches the profile.
func (p *Plan) Empty() bool {
	return len(p.Remove) == 0 && len(p.RemoveRoot) == 0 && len(p.Settings) == 0 &&
		len(p.AppsMissing) == 0 && p.HomeChange == "" && len(p.CompPending) == 0 && len(p.UserDisables) == 0
}

// NeedsRoot reports whether root-only work remains.
func (p *Plan) NeedsRoot() bool {
	return len(p.RemoveRoot) > 0 || len(p.CompPending) > 0 || len(p.UserDisables) > 0
}

// BuildPlan compares the live state with the profile.
func BuildPlan(ctx context.Context, dev *adb.Device, prof *profile.Profile, st *device.State) (*Plan, error) {
	p := &Plan{
		State: st, RootLive: st.Root,
		ProfileLabel: fmt.Sprintf("profile %s", prof.ID),
		SettingCount: len(prof.Settings),
		HomeActivity: prof.HomeActivity,
	}
	if err := prof.Matches(st.Facts()); err != nil {
		p.Compatible = false
		p.CompatWhy = []string{err.Error()}
	} else {
		p.Compatible = true
	}

	removeSet := map[string]bool{}
	for _, pkg := range prof.Remove {
		removeSet[pkg] = true
	}
	present := st.PresentSet()
	for _, pkg := range prof.Remove {
		if pkg == "" || !safePkg(pkg) {
			continue
		}
		if !present[pkg] {
			p.AlreadyGone++
			continue
		}
		if prof.IsProtected(pkg) {
			p.RemoveRoot = append(p.RemoveRoot, pkg)
		} else {
			p.Remove = append(p.Remove, pkg)
		}
	}

	for _, s := range prof.Settings {
		want := s.Value
		have, ok := st.Settings[device.SettingKey(s.Namespace, s.Key)]
		if !ok || have != want {
			p.Settings = append(p.Settings, SettingChange{Namespace: s.Namespace, Key: s.Key, Want: want, Have: have})
		}
	}

	enabled := st.EnabledSet()
	for _, a := range prof.CoreApps {
		if !enabled[a.Package] {
			if a.Required {
				p.AppsMissing = append(p.AppsMissing, a)
			} else {
				p.Optional = append(p.Optional, a)
			}
		}
	}
	for _, a := range prof.SuggestedApps {
		if !enabled[a.Package] {
			p.Optional = append(p.Optional, a)
		}
	}

	if prof.HomeActivity != "" && enabled[strings.SplitN(prof.HomeActivity, "/", 2)[0]] && st.HomeActivity != prof.HomeActivity {
		p.HomeChange = prof.HomeActivity
	}

	for _, c := range prof.DisableComponents {
		if st.Present(strings.SplitN(c.Component, "/", 2)[0]) {
			if !componentDisabled(ctx, dev, c.Component) {
				p.CompPending = append(p.CompPending, c.Component)
			}
		}
	}
	for _, u := range prof.ExtraUserDisables {
		if st.Present(u.Package) {
			p.UserDisables = append(p.UserDisables, u)
		}
	}
	return p, nil
}

// componentDisabled inspects `dumpsys package <pkg>` for disabledComponents.
func componentDisabled(ctx context.Context, dev *adb.Device, component string) bool {
	pkg, cls, ok := strings.Cut(component, "/")
	if !ok {
		return false
	}
	full := cls
	if strings.HasPrefix(cls, ".") {
		full = pkg + cls
	}
	out, err := dev.Shell(ctx, "dumpsys package "+pkg+" | sed -n '/disabledComponents:/,/enabledComponents:/p'")
	if err != nil {
		return false
	}
	for _, l := range lines(out) {
		if strings.TrimSpace(l) == full {
			return true
		}
	}
	return false
}

// Render writes a human-readable plan to w.
func (p *Plan) Render(w io.Writer) {
	st := p.State
	pr := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	good := func(format string, a ...any) {
		pr("  %s %s", ui.GlyphOK(), fmt.Sprintf(format, a...))
	}
	bad := func(format string, a ...any) {
		pr("  %s %s", ui.Red(ui.GlyphFail()+" "+fmt.Sprintf(format, a...)))
	}
	info := func(format string, a ...any) {
		pr("  %s %s", ui.Cyan("›"), fmt.Sprintf(format, a...))
	}
	note := func(format string, a ...any) {
		pr("  %s", ui.Dim(fmt.Sprintf(format, a...)))
	}
	section := func(title string) {
		pr("  %s", ui.Bold(title))
		if ui.Color {
			pr("  %s", ui.Grey(strings.Repeat("─", minInt(len(title)+2, 64))))
		}
	}
	blank := func() { pr("") }
	kv := func(k, format string, a ...any) {
		pr("  %s %s", ui.Dim(padRight(k, 16)), fmt.Sprintf(format, a...))
	}

	section("Device")
	kv("model", "%s · %s", st.Model, st.Device)
	kv("build", "%s · Android %s (API %s)", st.BuildLabel(), st.AndroidRelease, st.SDK)
	kv("kernel", "%s · %s", st.Kernel, st.ABI)
	if st.Root {
		kv("temp root", "live (uid 0 until next reboot)")
	} else {
		kv("temp root", "not active")
	}
	kv("home", "%s", orDash(st.HomeActivity))
	kv("settings", "%s", orDash(st.SettingsActivity))
	kv("third-party apps", "%d", len(st.ThirdParty))

	blank()
	section("Profile match")
	if p.Compatible {
		good("%s matches this device", p.ProfileLabel)
	} else {
		for _, why := range p.CompatWhy {
			bad("%s", why)
		}
		note("Nothing will be changed on an unmatched device; add a profile for this build instead.")
	}

	blank()
	section("Package plan")
	if len(p.Remove) == 0 && len(p.RemoveRoot) == 0 {
		good("all listed Amazon packages are already gone (%d checked)", p.AlreadyGone)
	}
	if len(p.Remove) > 0 {
		info("%d package(s) to uninstall for user 0 (ADB shell):", len(p.Remove))
		note("%s", wrapList(p.Remove, 4))
	}
	if len(p.RemoveRoot) > 0 {
		label := "needs a live temporary-root session (`firebreak root`)"
		if p.RootLive {
			label = "root is live — will uninstall now"
		}
		info("%d protected package(s) to uninstall for user 0 — %s:", len(p.RemoveRoot), label)
		note("%s", wrapList(p.RemoveRoot, 4))
	}
	if p.AlreadyGone > 0 && (len(p.Remove) > 0 || len(p.RemoveRoot) > 0) {
		note("%d listed package(s) are already uninstalled.", p.AlreadyGone)
	}

	blank()
	section("Settings plan")
	if len(p.Settings) == 0 {
		good("all %d privacy settings already match", p.SettingCount)
	} else {
		for _, c := range p.Settings {
			have := c.Have
			if have == "" {
				have = "(unset)"
			}
			info("%s: %s %s %s", c.FullKey(), ui.Red(have), ui.GlyphArrow(), ui.Green(c.Want))
		}
	}

	blank()
	section("Apps & surface")
	if p.HomeChange != "" {
		info("home activity %s %s %s", ui.Red(orDash(st.HomeActivity)), ui.GlyphArrow(), ui.Green(p.HomeChange))
	} else if p.HomeActivity != "" {
		good("home activity is already %s", p.HomeActivity)
	}
	for _, c := range p.CompPending {
		info("disable component %s (needs temporary root)", c)
	}
	for _, u := range p.UserDisables {
		info("disable %s for user %d (needs temporary root)", u.Package, u.User)
	}
	if len(p.AppsMissing) == 0 {
		good("all required core apps are installed")
	} else {
		info("%d required app(s) missing — install with `firebreak apps --yes`:", len(p.AppsMissing))
		for _, a := range p.AppsMissing {
			src := a.URL
			if a.Bundled {
				src = "bundled in firebreak"
			}
			note("• %s (%s) — %s", a.Name, a.Package, src)
		}
	}
	if len(p.Optional) > 0 {
		note("optional/suggested apps not installed: %s", appNames(p.Optional))
	}

	blank()
	if p.Empty() && p.Compatible {
		good("Device already matches the profile. Nothing to do.")
	} else if !p.Compatible {
		pr("  ! %s", ui.Yellow("Profile does not match this device — apply will refuse to run."))
	} else {
		var summary []string
		if n := len(p.Remove) + len(p.RemoveRoot); n > 0 {
			summary = append(summary, fmt.Sprintf("%d package(s) removed", n))
		}
		if n := len(p.Settings); n > 0 {
			summary = append(summary, fmt.Sprintf("%d setting(s) written", n))
		}
		if len(p.AppsMissing) > 0 {
			summary = append(summary, fmt.Sprintf("%d required app(s) to install", len(p.AppsMissing)))
		}
		if p.HomeChange != "" {
			summary = append(summary, "home screen switched")
		}
		if p.NeedsRoot() && !p.RootLive {
			summary = append(summary, "root-only steps deferred until `firebreak root` is run")
		}
		info("Plan: %s.", strings.Join(summary, ", "))
	}
}

func padRight(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len(s))
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// wrapList joins items with ", " and wraps at roughly width*10 characters.
func wrapList(items []string, indent int) string {
	const perLine = 72
	var b strings.Builder
	col := 0
	for i, it := range items {
		sep := ""
		if i > 0 {
			sep = ", "
		}
		if col > 0 && col+len(sep)+len(it) > perLine {
			b.WriteString(",\n" + strings.Repeat(" ", indent))
			col = 0
			b.WriteString(it)
			col += len(it)
			continue
		}
		b.WriteString(sep + it)
		col += len(sep) + len(it)
	}
	return b.String()
}

func appNames(apps []profile.App) string {
	names := make([]string, 0, len(apps))
	for _, a := range apps {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
