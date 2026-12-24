package device

import (
	"reflect"
	"testing"
)

func TestParseGetprop(t *testing.T) {
	out := "[ro.product.model]: [AFTMM]\r\n[ro.product.device]: [mantis]\r\n[persist.sys.timezone]: [Europe/London]\r\n\r\n"
	got := parseGetprop(out)
	want := map[string]string{
		"ro.product.model":     "AFTMM",
		"ro.product.device":    "mantis",
		"persist.sys.timezone": "Europe/London",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseGetprop = %#v, want %#v", got, want)
	}
}

func TestBuildNumberFromFingerprint(t *testing.T) {
	cases := map[string]string{
		"Amazon/mantis/mantis:6.0/NS6711/5908N:user/amz-p,release-keys": "5908N",
		"no-colons-here":            "",
		"a/b/c:1.0/X/123:user/test": "123",
	}
	for fp, want := range cases {
		if got := buildNumberFromFingerprint(fp); got != want {
			t.Errorf("buildNumberFromFingerprint(%q) = %q, want %q", fp, got, want)
		}
	}
}

func TestParseDumpsysPackages(t *testing.T) {
	dump := `Packages:
  Package [com.example.alpha] (a1b2c3):
    userId=10123
    codePath=/data/app/com.example.alpha-1
    versionCode=42 minSdk=24 targetSdk=36
    versionName=1.2.3
    pkgFlags=[ HAS_CODE ALLOW_CLEAR_USER_DATA ]

  Package [com.example.beta] (d4e5f6):
    userId=10124
    codePath=/data/app/com.example.beta-1
    versionCode=7 minSdk=22 targetSdk=30
    versionName=0.7-beta

Hidden system packages:
  Package [com.example.alpha] (a1b2c3):
    userId=10123
    codePath=/system/priv-app/alpha
    versionCode=1
    versionName=0.1-stock
`
	got := parseDumpsysPackages(dump)
	if len(got) != 2 {
		t.Fatalf("parsed %d packages, want 2: %#v", len(got), got)
	}
	a := got["com.example.alpha"]
	if a.VersionName != "1.2.3" || a.VersionCode != "42" || a.UserID != 10123 || a.CodePath != "/data/app/com.example.alpha-1" {
		t.Errorf("alpha = %#v (first occurrence should win)", a)
	}
	b := got["com.example.beta"]
	if b.VersionName != "0.7-beta" || b.VersionCode != "7" || b.UserID != 10124 {
		t.Errorf("beta = %#v", b)
	}
}
