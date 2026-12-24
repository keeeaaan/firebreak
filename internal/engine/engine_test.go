package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/keeeaaan/firebreak/internal/adb"
	"github.com/keeeaaan/firebreak/internal/profile"
)

func TestParseMarkersAndOutputOK(t *testing.T) {
	out := strings.Join([]string{
		"@@uninstall com.amazon.venezia",
		"Success",
		"@@uninstall com.amazon.stuck",
		"Failure [DELETE_FAILED_INTERNAL_ERROR]",
		"@@component com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler",
		"Component {com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler} new state: disabled-component",
		"@@userdisable 10 com.amazon.hybridadidservice",
		"Package com.amazon.hybridadidservice new state: disabled-user",
		"@@uninstall com.amazon.missing",
		"Failure [not installed for 0]",
	}, "\n")
	steps := parseMarkers(out)
	if len(steps) != 5 {
		t.Fatalf("got %d steps, want 5: %#v", len(steps), steps)
	}
	wantOK := []bool{true, false, true, true, false}
	for i, s := range steps {
		if got := outputOK(s.kind, s.result); got != wantOK[i] {
			t.Errorf("step %d (%s %s): outputOK = %v, want %v (result %q)", i, s.kind, s.arg, got, wantOK[i], s.result)
		}
	}
	if steps[2].kind != "component" || steps[2].arg != "com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler" {
		t.Errorf("component step parsed wrong: %#v", steps[2])
	}
	if steps[3].kind != "userdisable" || steps[3].arg != "10 com.amazon.hybridadidservice" {
		t.Errorf("userdisable step parsed wrong: %#v", steps[3])
	}
}

func TestOutputOKRejectsErrorText(t *testing.T) {
	if outputOK("uninstall", "Success") != true {
		t.Error("plain Success should be ok")
	}
	if outputOK("uninstall", "Error: java.lang.SecurityException") {
		t.Error("SecurityException must not count as ok")
	}
	if outputOK("component", "") {
		t.Error("empty component output must not count as ok")
	}
}

func TestShellArg(t *testing.T) {
	cases := map[string]string{
		"1":                                    "1",
		"off":                                  "off",
		"00000000-0000-0000-0000-000000000001": "00000000-0000-0000-0000-000000000001",
		"":                                     "''",
		"hello world":                          "'hello world'",
		"it's":                                 `'it'\''s'`,
	}
	for in, want := range cases {
		if got := shellArg(in); got != want {
			t.Errorf("shellArg(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsDirectAPK(t *testing.T) {
	cases := map[string]bool{
		"https://f-droid.org/F-Droid.apk":                         true,
		"https://github.com/x/y/releases/download/v1/app.APK?x=1": true,
		"https://github.com/yuliskov/SmartTube/releases":          false,
		"https://github.com/x/y/releases/tag/v2.5.0":              false,
		"ftp://example.com/app.apk":                               false,
		"":                                                        false,
	}
	for in, want := range cases {
		if got := isDirectAPK(in); got != want {
			t.Errorf("isDirectAPK(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPackageNameGuards(t *testing.T) {
	good := []string{"com.nuvio.tv", "org.fdroid.fdroid", "com.kj.fstvsettings"}
	bad := []string{"", "nodot", "com..double", "com.foo;rm -rf /", "com.foo bar", "1com.foo"}
	for _, p := range good {
		if !safePkg(p) {
			t.Errorf("safePkg(%q) = false, want true", p)
		}
	}
	for _, p := range bad {
		if safePkg(p) {
			t.Errorf("safePkg(%q) = true, want false", p)
		}
	}
}

func TestWrapList(t *testing.T) {
	got := wrapList([]string{"a", "b", "c"}, 4)
	if got != "a, b, c" {
		t.Errorf("wrapList short = %q", got)
	}
	many := make([]string, 30)
	for i := range many {
		many[i] = "com.example.package.name"
	}
	got = wrapList(many, 4)
	if !strings.Contains(got, "\n    ") {
		t.Errorf("wrapList should wrap long lists, got %q", got)
	}
}

func TestSanitizeSerial(t *testing.T) {
	if got := sanitizeSerial("192.168.1.50:5555"); got != "192.168.1.50_5555" {
		t.Errorf("sanitizeSerial = %q", got)
	}
	if got := sanitizeSerial(""); got != "device" {
		t.Errorf("sanitizeSerial empty = %q", got)
	}
}

// TestLiveVerify is an opt-in integration test against a real Stick.
// Run with: FIREBREAK_TEST_SERIAL=ip:5555 go test ./internal/engine -run TestLiveVerify -v
func TestLiveVerify(t *testing.T) {
	serial := getenv("FIREBREAK_TEST_SERIAL")
	if serial == "" {
		t.Skip("set FIREBREAK_TEST_SERIAL to run the live verification test")
	}
	prof, err := profile.Load("mantis-ns6711")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	env := &Env{Dev: &adb.Device{Serial: serial}, Prof: prof}
	checks, _, err := Verify(ctx, env, nil)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	for _, c := range checks {
		if !c.OK {
			t.Errorf("check failed: %s — %s", c.Name, c.Detail)
		}
	}
}
