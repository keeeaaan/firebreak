package profile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedProfileLoadsAndValidates(t *testing.T) {
	p, err := Load("mantis-ns6711")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, want := p.ID, "mantis-ns6711"; got != want {
		t.Errorf("ID = %q, want %q", got, want)
	}
	if len(p.Remove) != 111 {
		t.Errorf("remove list has %d packages, want 111", len(p.Remove))
	}
	if len(p.Protected) != 51 {
		t.Errorf("protected list has %d packages, want 51", len(p.Protected))
	}
	for _, pkg := range p.Protected {
		if !p.InRemove(pkg) {
			t.Errorf("protected package %s is not in remove", pkg)
		}
	}
	for _, pkg := range p.CoreKeep {
		if p.InRemove(pkg) {
			t.Errorf("core_keep package %s is in the removal list", pkg)
		}
		if p.IsProtected(pkg) {
			t.Errorf("core_keep package %s is in the protected list", pkg)
		}
	}
	for _, must := range []string{"com.amazon.vizzini", "com.amazon.imp", "com.amazon.fireinputdevices", "com.amazon.tv.ime", "com.amazon.tv.settings.v2"} {
		if !p.IsCoreKeep(must) {
			t.Errorf("expected %s to be core_keep", must)
		}
	}
	if p.InRemove("com.amazon.dcp") {
		t.Error("com.amazon.dcp should stay off the removal list (account fallback kept)")
	}
	if len(p.Settings) != 9 {
		t.Errorf("settings count = %d, want 9", len(p.Settings))
	}
	if p.HomeActivity != "com.techgenius.tvoslauncher/.MainActivity" {
		t.Errorf("unexpected home activity %q", p.HomeActivity)
	}
	if p.SettingsActivity != "com.kj.fstvsettings/.SettingsHubActivity" {
		t.Errorf("unexpected settings activity %q", p.SettingsActivity)
	}
	for _, a := range p.CoreApps {
		if a.Bundled && a.Package != "com.kj.fstvsettings" {
			t.Errorf("unexpected bundled app %s", a.Package)
		}
	}
}

func TestProfileList(t *testing.T) {
	ids := List()
	found := false
	for _, id := range ids {
		if id == "mantis-ns6711" {
			found = true
		}
	}
	if !found {
		t.Fatalf("List() = %v, want it to contain mantis-ns6711", ids)
	}
}

func TestMatches(t *testing.T) {
	p, err := Load("mantis-ns6711")
	if err != nil {
		t.Fatal(err)
	}
	good := Facts{
		Model: "AFTMM", Device: "mantis", BuildDisplay: "NS6711", BuildIncremental: "0011644900484",
		SDK: "25", Fingerprint: "Amazon/mantis/mantis:6.0/NS6711/5908N:user/amz-p,release-keys",
	}
	if err := p.Matches(good); err != nil {
		t.Errorf("expected match, got %v", err)
	}
	bad := good
	bad.Model = "AFTMM2"
	if err := p.Matches(bad); err == nil || !strings.Contains(err.Error(), "model") {
		t.Errorf("expected model mismatch, got %v", err)
	}
	bad = good
	bad.SDK = "28"
	if err := p.Matches(bad); err == nil || !strings.Contains(err.Error(), "API") {
		t.Errorf("expected API mismatch, got %v", err)
	}
	bad = good
	bad.BuildDisplay = "NS6720"
	bad.BuildIncremental = "0001"
	if err := p.Matches(bad); err == nil || !strings.Contains(err.Error(), "build") {
		t.Errorf("expected build mismatch, got %v", err)
	}
}

func TestValidationRejectsUnsafeProfiles(t *testing.T) {
	cases := []struct {
		name string
		edit func(p *Profile)
		want string
	}{
		{"core keep conflict", func(p *Profile) { p.Remove = append(p.Remove, "com.amazon.vizzini") }, "core_keep"},
		{"protected not removed", func(p *Profile) { p.Protected = append(p.Protected, "com.example.unlisted") }, "not in remove"},
		{"bad package", func(p *Profile) { p.Remove = append(p.Remove, "not a package") }, "invalid package"},
		{"duplicate", func(p *Profile) { p.Remove = append(p.Remove, p.Remove[0]) }, "duplicate"},
		{"bad namespace", func(p *Profile) { p.Settings[0].Namespace = "system_evil" }, "namespace"},
		{"empty remove", func(p *Profile) { p.Remove = nil }, "empty"},
		{"bad component", func(p *Profile) {
			p.DisableComponents = append(p.DisableComponents, ComponentDisable{Component: "no-slash"})
		}, "component"},
		{"non-https app", func(p *Profile) {
			p.CoreApps = append(p.CoreApps, App{Package: "com.example.app", Name: "x", URL: "ftp://x"})
		}, "http"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, err := Load("mantis-ns6711")
			if err != nil {
				t.Fatal(err)
			}
			cp := *base
			cp.Remove = append([]string{}, base.Remove...)
			cp.Protected = append([]string{}, base.Protected...)
			cp.Settings = append([]Setting{}, base.Settings...)
			cp.DisableComponents = append([]ComponentDisable{}, base.DisableComponents...)
			cp.CoreApps = append([]App{}, base.CoreApps...)
			tc.edit(&cp)
			// Round-trip through disk so Load's decode + validation runs.
			raw, err := os.ReadFile(filepath.Join("profiles", "mantis-ns6711.json"))
			if err != nil {
				t.Fatal(err)
			}
			_ = raw
			b, err := marshalProfile(&cp)
			if err != nil {
				t.Fatal(err)
			}
			tmp := filepath.Join(t.TempDir(), "p.json")
			if err := os.WriteFile(tmp, b, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = Load(tmp)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
