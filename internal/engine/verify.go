package engine

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/keeeaaan/firebreak/internal/device"
	"github.com/keeeaaan/firebreak/internal/ui"
)

// Check is one verification assertion. OK=false is a failure; Warn marks a
// non-fatal observation.
type Check struct {
	Name   string
	OK     bool
	Warn   bool
	Detail string
}

// Verify inspects the live device and checks it against the profile. It never
// writes anything. The returned slice always has one entry per assertion.
func Verify(ctx context.Context, env *Env, logf func(string)) ([]Check, *device.State, error) {
	st, err := Scan(ctx, env, logf)
	if err != nil {
		return nil, nil, err
	}
	prof := env.Prof
	var checks []Check
	add := func(name string, ok bool, detail string) {
		checks = append(checks, Check{Name: name, OK: ok, Detail: detail})
	}

	// 1. Profile match.
	if err := prof.Matches(st.Facts()); err != nil {
		add("profile match", false, err.Error())
	} else {
		add("profile match", true, fmt.Sprintf("%s · %s · %s · API %s", prof.ID, st.Model, st.BuildLabel(), st.SDK))
	}

	// 2. Every listed package is gone for user 0.
	var stillPresent []string
	for _, pkg := range prof.Remove {
		if st.Present(pkg) {
			stillPresent = append(stillPresent, pkg)
		}
	}
	if len(stillPresent) == 0 {
		add("removal list", true, fmt.Sprintf("all %d listed packages are uninstalled for user 0", len(prof.Remove)))
	} else {
		detail := fmt.Sprintf("%d of %d still present: %s", len(stillPresent), len(prof.Remove), strings.Join(stillPresent, ", "))
		add("removal list", false, detail)
	}

	// 3. Amazon bloat ceiling.
	if len(st.AmazonEnabled) <= prof.Expect.AmazonEnabledMax {
		add("Amazon package ceiling", true, fmt.Sprintf("%d Amazon packages enabled (limit %d)", len(st.AmazonEnabled), prof.Expect.AmazonEnabledMax))
	} else {
		add("Amazon package ceiling", false, fmt.Sprintf("%d Amazon packages enabled — over the limit of %d; packages may have returned", len(st.AmazonEnabled), prof.Expect.AmazonEnabledMax))
	}

	// 4. Privacy settings.
	var badSettings []string
	for _, s := range prof.Settings {
		have := st.Settings[device.SettingKey(s.Namespace, s.Key)]
		if have != s.Value {
			got := have
			if got == "" {
				got = "(unset)"
			}
			badSettings = append(badSettings, fmt.Sprintf("%s/%s = %s (want %s)", s.Namespace, s.Key, got, s.Value))
		}
	}
	if len(badSettings) == 0 {
		add("privacy settings", true, fmt.Sprintf("all %d settings match", len(prof.Settings)))
	} else {
		add("privacy settings", false, strings.Join(badSettings, "; "))
	}

	// 5. Settings resolves to the hub.
	if prof.SettingsActivity != "" {
		add("Settings hub", st.SettingsActivity == prof.SettingsActivity,
			fmt.Sprintf("android.settings.SETTINGS %s %s", ui.GlyphArrow(), orDash(st.SettingsActivity)))
	}

	// 6. Home screen.
	if prof.HomeActivity != "" {
		add("Home screen", st.HomeActivity == prof.HomeActivity,
			fmt.Sprintf("HOME %s %s", ui.GlyphArrow(), orDash(st.HomeActivity)))
	}

	// 7. Required apps.
	enabled := st.EnabledSet()
	var missing []string
	for _, a := range prof.CoreApps {
		if a.Required && !enabled[a.Package] {
			missing = append(missing, a.Package)
		}
	}
	if len(missing) == 0 {
		add("required apps", true, "all required core apps are installed")
	} else {
		add("required apps", false, "missing: "+strings.Join(missing, ", ")+" (run `firebreak apps --yes`)")
	}

	// 8. Temporary root state (warning, not failure, until the Stick reboots).
	if st.Root {
		checks = append(checks, Check{Name: "temporary root", OK: true, Warn: true, Detail: "uid 0 is still live — reboot the Stick to drop it"})
	} else {
		add("temporary root", true, "no root shell (temporary root is dropped)")
	}

	// 9. ADB over network stays enabled (warning only).
	if st.AdbTcpPort == "5555" || st.AdbEnabled == "1" {
		detail := fmt.Sprintf("adb_enabled=%s", orDash(st.AdbEnabled))
		if st.AdbTcpPort != "" {
			detail += fmt.Sprintf(", tcp port %s", st.AdbTcpPort)
		}
		add("ADB over network", true, detail)
	} else {
		checks = append(checks, Check{Name: "ADB over network", OK: true, Warn: true, Detail: "could not confirm ADB TCP 5555 is enabled"})
	}

	return checks, st, nil
}

// RenderChecks writes the verification report and returns counts.
func RenderChecks(w io.Writer, checks []Check) (pass, warn, fail int) {
	for _, c := range checks {
		switch {
		case !c.OK:
			fail++
			fmt.Fprintf(w, "  %s %s — %s\n", ui.Red(ui.GlyphFail()), ui.Bold(c.Name), c.Detail)
		case c.Warn:
			warn++
			label := "!"
			if ui.Color {
				label = ui.Yellow("▲")
			}
			fmt.Fprintf(w, "  %s %s — %s\n", label, ui.Bold(c.Name), c.Detail)
		default:
			pass++
			fmt.Fprintf(w, "  %s %s — %s\n", ui.Green(ui.GlyphOK()), ui.Bold(c.Name), ui.Dim(c.Detail))
		}
	}
	return pass, warn, fail
}
