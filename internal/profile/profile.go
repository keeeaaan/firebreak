// Package profile loads and validates Firebreak's data-driven device profiles.
// Profiles are embedded in the binary and can also be loaded from disk.
package profile

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

//go:embed profiles/*.json
var embedded embed.FS

// Facts are the device properties a profile is matched against.
type Facts struct {
	Model            string
	Device           string
	BuildDisplay     string
	BuildIncremental string
	SDK              string
	Fingerprint      string
}

// Match lists the properties a device must have for a profile to apply.
type Match struct {
	Model               string `json:"model,omitempty"`
	Device              string `json:"device,omitempty"`
	BuildPrefix         string `json:"build_prefix,omitempty"`
	API                 string `json:"api,omitempty"`
	FingerprintContains string `json:"fingerprint_contains,omitempty"`
}

// Expect describes the healthy end state a profile verifies against.
type Expect struct {
	AmazonEnabledMax int    `json:"amazon_enabled_max"`
	Note             string `json:"note,omitempty"`
}

// Setting is one Android setting to write.
type Setting struct {
	Namespace string `json:"namespace"` // secure, global or system
	Key       string `json:"key"`
	Value     string `json:"value"`
}

// App is an application the profile knows how to install.
type App struct {
	Package  string `json:"package"`
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	URL      string `json:"url,omitempty"`
	Bundled  bool   `json:"bundled,omitempty"`
	Required bool   `json:"required,omitempty"`
	Note     string `json:"note,omitempty"`
}

// UserDisable disables a package for a secondary Android user.
type UserDisable struct {
	User    int    `json:"user"`
	Package string `json:"package"`
}

// ComponentDisable disables a single component (package/.Class).
type ComponentDisable struct {
	Component string `json:"component"`
	Note      string `json:"note,omitempty"`
}

// Profile is the complete declarative description of a de-Amazoned device.
type Profile struct {
	ID                string             `json:"id"`
	Name              string             `json:"name"`
	Description       string             `json:"description"`
	Match             Match              `json:"match"`
	Expect            Expect             `json:"expect"`
	HomeActivity      string             `json:"home_activity,omitempty"`
	SettingsActivity  string             `json:"settings_activity,omitempty"`
	Settings          []Setting          `json:"settings"`
	Remove            []string           `json:"remove"`
	Protected         []string           `json:"protected"`
	CoreKeep          []string           `json:"core_keep"`
	KeepHint          string             `json:"keep_hint,omitempty"`
	DisableComponents []ComponentDisable `json:"disable_components,omitempty"`
	ExtraUserDisables []UserDisable      `json:"extra_user_disables,omitempty"`
	CoreApps          []App              `json:"core_apps,omitempty"`
	SuggestedApps     []App              `json:"suggested_apps,omitempty"`
	Notes             []string           `json:"notes,omitempty"`

	protected map[string]bool
	remove    map[string]bool
	coreKeep  map[string]bool
}

var pkgRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`)

var validNamespaces = map[string]bool{"secure": true, "global": true, "system": true}

// PackageNameValid reports whether s looks like an Android package name.
func PackageNameValid(s string) bool { return pkgRe.MatchString(s) }

// ComponentValid reports whether s looks like package/.Class or package/full.Class.
func ComponentValid(s string) bool {
	pkg, cls, ok := strings.Cut(s, "/")
	if !ok || !pkgRe.MatchString(pkg) || cls == "" || strings.ContainsAny(cls, " \t\n'\"`$") {
		return false
	}
	return true
}

// List returns the IDs of the embedded profiles, sorted.
func List() []string {
	entries, err := embedded.ReadDir("profiles")
	if err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(ids)
	return ids
}

// Load reads a profile by embedded ID (e.g. "mantis-ns6711") or by path to a
// JSON file.
func Load(idOrPath string) (*Profile, error) {
	var data []byte
	var err error
	if strings.HasSuffix(idOrPath, ".json") || strings.ContainsRune(idOrPath, os.PathSeparator) || strings.Contains(idOrPath, "/") {
		data, err = os.ReadFile(idOrPath)
	} else {
		data, err = embedded.ReadFile(path.Join("profiles", idOrPath+".json"))
	}
	if err != nil {
		return nil, fmt.Errorf("load profile %q: %w (available: %s)", idOrPath, err, strings.Join(List(), ", "))
	}
	var p Profile
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("parse profile %q: %w", idOrPath, err)
	}
	if err := p.init(); err != nil {
		return nil, fmt.Errorf("profile %q: %w", idOrPath, err)
	}
	return &p, nil
}

func (p *Profile) init() error {
	p.remove = make(map[string]bool, len(p.Remove))
	for _, pkg := range p.Remove {
		if !PackageNameValid(pkg) {
			return fmt.Errorf("invalid package name in remove: %q", pkg)
		}
		if p.remove[pkg] {
			return fmt.Errorf("duplicate package in remove: %s", pkg)
		}
		p.remove[pkg] = true
	}
	p.protected = make(map[string]bool, len(p.Protected))
	for _, pkg := range p.Protected {
		if !p.remove[pkg] {
			return fmt.Errorf("protected package %q is not in remove", pkg)
		}
		p.protected[pkg] = true
	}
	p.coreKeep = make(map[string]bool, len(p.CoreKeep))
	for _, pkg := range p.CoreKeep {
		if !PackageNameValid(pkg) {
			return fmt.Errorf("invalid package name in core_keep: %q", pkg)
		}
		if p.remove[pkg] {
			return fmt.Errorf("refusing profile: %q is protected by core_keep but listed in remove", pkg)
		}
		p.coreKeep[pkg] = true
	}
	if p.ID == "" || p.Name == "" {
		return fmt.Errorf("id and name are required")
	}
	if len(p.Remove) == 0 {
		return fmt.Errorf("remove list is empty")
	}
	if p.Expect.AmazonEnabledMax <= 0 {
		return fmt.Errorf("expect.amazon_enabled_max must be > 0")
	}
	for _, s := range p.Settings {
		if !validNamespaces[s.Namespace] {
			return fmt.Errorf("setting %s/%s: namespace must be secure, global or system", s.Namespace, s.Key)
		}
		if strings.TrimSpace(s.Key) == "" || strings.ContainsAny(s.Key, "\n\r") {
			return fmt.Errorf("invalid setting key %q", s.Key)
		}
		if strings.ContainsAny(s.Value, "\n\r") {
			return fmt.Errorf("invalid value for setting %s/%s", s.Namespace, s.Key)
		}
	}
	for _, u := range p.ExtraUserDisables {
		if u.User <= 0 || !PackageNameValid(u.Package) {
			return fmt.Errorf("invalid extra_user_disable %+v", u)
		}
	}
	for _, c := range p.DisableComponents {
		if !ComponentValid(c.Component) {
			return fmt.Errorf("invalid component %q", c.Component)
		}
	}
	for _, a := range append(append([]App{}, p.CoreApps...), p.SuggestedApps...) {
		if !PackageNameValid(a.Package) {
			return fmt.Errorf("invalid app package %q", a.Package)
		}
		if a.Bundled {
			continue
		}
		if !a.Bundled && a.URL != "" && !strings.HasPrefix(a.URL, "https://") && !strings.HasPrefix(a.URL, "http://") {
			return fmt.Errorf("app %s: url must be http(s)", a.Package)
		}
	}
	for _, f := range []struct{ name, val string }{
		{"home_activity", p.HomeActivity}, {"settings_activity", p.SettingsActivity},
	} {
		if f.val != "" && !ComponentValid(f.val) {
			return fmt.Errorf("invalid %s %q", f.name, f.val)
		}
	}
	return nil
}

// IsProtected reports whether pkg needs temporary root to uninstall.
func (p *Profile) IsProtected(pkg string) bool { return p.protected[pkg] }

// IsCoreKeep reports whether pkg is on the never-remove list.
func (p *Profile) IsCoreKeep(pkg string) bool { return p.coreKeep[pkg] }

// InRemove reports whether pkg is in the removal list.
func (p *Profile) InRemove(pkg string) bool { return p.remove[pkg] }

// Matches checks the device facts against the profile's match block.
// It returns a descriptive error listing every mismatch.
func (p *Profile) Matches(f Facts) error {
	var bad []string
	if p.Match.Model != "" && f.Model != p.Match.Model {
		bad = append(bad, fmt.Sprintf("model: device is %q, profile wants %q", f.Model, p.Match.Model))
	}
	if p.Match.Device != "" && f.Device != p.Match.Device {
		bad = append(bad, fmt.Sprintf("device: device is %q, profile wants %q", f.Device, p.Match.Device))
	}
	if p.Match.API != "" && f.SDK != p.Match.API {
		bad = append(bad, fmt.Sprintf("API level: device is %q, profile wants %q", f.SDK, p.Match.API))
	}
	if p.Match.BuildPrefix != "" {
		disp := f.BuildDisplay
		if disp == "" {
			disp = f.BuildIncremental
		}
		if !strings.HasPrefix(disp, p.Match.BuildPrefix) && !strings.HasPrefix(f.BuildIncremental, p.Match.BuildPrefix) {
			bad = append(bad, fmt.Sprintf("build: device is %q / %q, profile wants prefix %q", f.BuildDisplay, f.BuildIncremental, p.Match.BuildPrefix))
		}
	}
	if p.Match.FingerprintContains != "" && !strings.Contains(f.Fingerprint, p.Match.FingerprintContains) {
		bad = append(bad, fmt.Sprintf("fingerprint: %q does not contain %q", f.Fingerprint, p.Match.FingerprintContains))
	}
	if len(bad) > 0 {
		return fmt.Errorf("device does not match profile %s: %s", p.ID, strings.Join(bad, "; "))
	}
	return nil
}

// MatchSummary is a human-readable description of the profile's match block.
func (p *Profile) MatchSummary() string {
	var parts []string
	if p.Match.Model != "" {
		parts = append(parts, "model "+p.Match.Model)
	}
	if p.Match.Device != "" {
		parts = append(parts, "device "+p.Match.Device)
	}
	if p.Match.BuildPrefix != "" {
		parts = append(parts, "build "+p.Match.BuildPrefix+"*")
	}
	if p.Match.API != "" {
		parts = append(parts, "API "+p.Match.API)
	}
	return strings.Join(parts, " · ")
}
