<p align="center">
  <img src="assets/banner.svg" alt="Firebreak — cut Fire OS loose from Amazon's telemetry" width="100%">
</p>

<p align="center">
  <a href="https://github.com/keeeaaan/firebreak/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/keeeaaan/firebreak/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/keeeaaan/firebreak/releases"><img alt="Latest release" src="https://img.shields.io/github/v/release/keeeaaan/firebreak?color=ff8a1f&label=release"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-3ddc84.svg"></a>
  <img alt="Go 1.22+" src="https://img.shields.io/badge/go-1.22%2B-00add8.svg">
  <img alt="No telemetry" src="https://img.shields.io/badge/telemetry-none-8b5cf6.svg">
  <a href="https://keeeaaan.github.io/firebreak/"><img alt="Website" src="https://img.shields.io/badge/website-keeeaaan.github.io%2Ffirebreak-ffb020.svg"></a>
</p>

**Firebreak** is a small, opinionated command-line tool that de-Amazons a Fire TV Stick while keeping Alexa, the remote, streaming apps and settings working — and can then **twin** your finished Stick onto another one. It is dry-run by default, never guesses package names, and verifies the end state instead of trusting exit codes.

It is built from a real, twice-repeated procedure on **Fire TV Stick 4K (1st gen, `mantis`, Fire OS 6.7.1.1 / NS6711.5908, Android 7.1.2 / API 25)**.

> [!IMPORTANT]
> Firebreak is for **your own devices**. It removes Amazon software, temporarily roots your Stick (through a third-party exploit you build yourself), and may void your warranty or breach Amazon's terms of service. Read [Safety model](#safety-model) and [Honest limits](#honest-limits) before you start.

---

## What it does

- **Removes 111 Amazon packages** for user 0: store, OTA, RDM, telemetry, ads, shopping, launcher, onboarding. 60 can go over plain ADB; **51 are protected** and need a live temporary-root session.
- **Keeps the useful Amazon bits**: Alexa/Vizzini, account/identity (IMP, DCP libraries), remote, keyboard and Bluetooth, Settings core, WebView and framework providers. A validated `core_keep` list enforces this.
- **Writes 9 privacy settings**: reserved non-zero ad ID, limit ad tracking (Amazon + non-Amazon), interest-based ads off, ACR off, Wi-Fi scanning off, Private DNS off.
- **Replaces the surface**: tvOS Launcher as home, and a bundled **Firebreak TV Settings hub** (`com.kj.fstvsettings`) so the Settings button still works after the stock hub is disabled. Uses [Beeb](https://github.com/blaze237/beeb-android) instead of the App Store-dependent BBC iPlayer.
- **Twins Sticks**: pulls missing APKs **from the source Stick** and, with temporary root on both, migrates app state (`shared_prefs`, `files`, `no_backup`, `databases`) with the target's own uid and `restorecon` — no caches, no guessing.
- **Verifies the result**: 9 checks with a non-zero exit code on failure — used in CI-style test runs against real Sticks.

<p align="center">
  <img src="assets/demo.svg" alt="firebreak verify output: all nine checks pass" width="100%">
</p>

## Install

**Download a binary** from [Releases](https://github.com/keeeaaan/firebreak/releases) (Linux, macOS, Windows; amd64/arm64/armv7) and put `firebreak` on your `PATH`.

**Or build from source** (Go 1.22+):

```sh
git clone https://github.com/keeeaaan/firebreak.git
cd firebreak
make build            # -> ./bin/firebreak
# or: go install github.com/keeeaaan/firebreak@latest
```

You also need [Android platform-tools](https://developer.android.com/tools/releases/platform-tools) (`adb`) on your `PATH`.

## Quick start

```sh
# 0. On the Stick: Settings → My Fire TV → Developer options → ADB debugging ON
#    (Fire OS also allows "Apps from unknown sources".) Note the Stick's IP.

firebreak connect 192.168.1.50:5555
firebreak scan   -s 192.168.1.50:5555 -o before.json   # read-only snapshot
firebreak plan   -s 192.168.1.50:5555                  # read the diff, change nothing

firebreak apply  -s 192.168.1.50:5555 --yes            # privacy settings + 60 shell-safe uninstalls
firebreak apps   -s 192.168.1.50:5555 --yes            # hub (bundled), tvOS Launcher, Beeb, F-Droid, Aurora

# Temporary root, via an upstream GhostLock build you make yourself (see below)
firebreak root   -s 192.168.1.50:5555 --ghostlock-dir ~/GhostLock/dist/ghostlock-mantis-*

firebreak apply  -s 192.168.1.50:5555 --yes            # 51 protected uninstalls, Settings handler, home
# ^ waits 25 s after changing packages so Fire OS flushes package-restrictions.xml

# Reboot the Stick, give it ~20 s, then prove it:
firebreak verify -s 192.168.1.50:5555                  # exit 0 = all checks pass
```

> Replace `192.168.1.50` with your Stick's address. `-s` is optional when exactly one device is online.
> `firebreak` never reboots unless you pass `--reboot`; the flush wait always runs after package changes.

### Getting temporary root (GhostLock)

Firebreak ships **no exploit code**. The `root` command orchestrates [GhostLock](https://github.com/R0rt1z2/GhostLock) by R0rt1z2 — a flaky, temporary root for `mantis` — and only runs its `root.sh`. Build it once:

```sh
git clone --depth 1 --branch 4.4 https://github.com/R0rt1z2/GhostLock.git
cd GhostLock && PROJECT=mantis ./makedist.sh    # needs the Android NDK (set ANDROID_NDK_HOME or ANDROID_NDK_ROOT)
# -> dist/ghostlock-mantis-v1.3.0/root.sh
```

Then run `firebreak root -s <serial> --ghostlock-dir <that directory>`. It sets `ANDROID_SERIAL`, runs `root.sh 15`, and polls `su -c id` for uid 0. Root lasts until the next reboot. **Never** run GhostLock's preloader/LK/downgrade (kamakiri) scripts — Firebreak never invokes them.

## Commands

| Command | What it does | Changes the device? |
|---|---|---|
| `firebreak devices` | List adb devices | No |
| `firebreak connect <ip[:port]>` | `adb connect` (default port 5555) | No |
| `firebreak scan [-o FILE] [--json]` | Snapshot: props, packages, third-party apps + versions, settings, resolvers, root state | No |
| `firebreak plan [--json]` | The exact diff between the device and the profile | No |
| `firebreak apply [--yes]` | Settings, uninstall/disable, home; snapshot written first; flush wait after changes | Only with `--yes` |
| `firebreak root --ghostlock-dir DIR` | Run your GhostLock build and wait for uid 0 | Temp root until reboot |
| `firebreak apps [--yes] [--optional] [--only PKG]` | Install profile apps (hub embedded; others from official URLs); never downgrades | Only with `--yes` |
| `firebreak twin -s SRC -d DST [--data PKG,...] [--yes]` | Copy missing apps from the source and optionally migrate app state | Dry-run without `--yes` |
| `firebreak verify [--json]` | Check the live device against the profile; exit 1 on failure | No |
| `firebreak profile [list\|show ID]` | Inspect the embedded profile (`--profile-file PATH` for your own) | No |

Common flags: `-s, --serial`, `--profile <id>` (default `mantis-ns6711`), `--profile-file <path>`, `--no-color` (or `NO_COLOR=1`).

`apply` phases: `--phases settings,debloat,components,home`, plus `--flush-wait 25s`, `--reboot`, `--backup-dir DIR`, `--no-backup`.
`twin` flags: `--no-apps`, `--exclude PKG,...`, `--data PKG,...`, `--reboot`, `--backup-dir DIR`.

## What changes on your Stick

**Profile `mantis-ns6711`** matches only `model AFTMM`, `device mantis`, build `NS6711*`, API 25, fingerprint containing `Amazon/mantis/mantis`. On any other device, `apply` refuses to run and `verify` fails the profile check.

| Area | Change |
|---|---|
| Amazon packages | 111 uninstalled for user 0 (51 of them need temp root). After apply: **61–62 Amazon packages enabled** (ceiling 62), covering Alexa, account, remote, keyboard, Settings, WebView, providers |
| Privacy settings (9) | `advertising_id` → `00000000-0000-0000-0000-000000000001` (a reserved non-zero UUID; all-zero gets regenerated by system_server), `limit_ad_tracking=1`, `amz_limit_ad_tracking=1`, `non_amz_limit_ad_tracking=1`, `interest_based_ads=0`, `setting.com.amazon.tv.acr.enabled=0`, `wifi_scan_always_enabled=0`, `private_dns_mode=off`, `advertisingIdApp:advertisingId:value` → same UUID |
| Settings hub | `com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler` disabled under temp root → `android.settings.SETTINGS` resolves to `com.kj.fstvsettings/.SettingsHubActivity` |
| Child-profile ads | `com.amazon.hybridadidservice` disabled for user 10 |
| Home | `com.techgenius.tvoslauncher/.MainActivity` set as home |
| Apps | Required: Firebreak TV Settings hub (bundled), tvOS Launcher v2.5.0, Beeb (Fire TV fork). Optional: F-Droid, Aurora Store, SmartTube. Suggested: Nuvio, Tailscale (1.44.0 on API 25) |

The full list, with the `protected` and `core_keep` sets, is in [`internal/profile/profiles/mantis-ns6711.json`](internal/profile/profiles/mantis-ns6711.json) — plain JSON, no magic. `firebreak profile show` prints it.

**Kept on purpose** (`core_keep`, validated disjoint from `remove`): `com.amazon.vizzini`, `com.amazon.vizzini.ftvcds`, `com.amazon.alexa.datastore.app`, `com.amazon.imp`, `com.amazon.dcp.contracts.*`, `com.amazon.identity.auth.device.authorization`, `com.amazon.mvpdauth`, `com.amazon.dpcclient`, `com.amazon.fireinputdevices`, `com.amazon.autopairservice`, `com.amazon.tv.ime`, Bluetooth packages, `com.amazon.tv.settings.v2`/`.core`, WebView, provider/framework packages, YouTube.

> `com.amazon.dcp` itself is deliberately **not** in the removal list: one of our two Sticks still runs it and a fully de-Amazoned Stick without it also works — keeping it is the conservative choice.

## Safety model

| Guard | How it works |
|---|---|
| **Dry-run by default** | `apply`, `apps` and `twin` only change anything with `--yes`. `scan`, `plan` and `verify` are read-only. |
| **Profile match required** | `apply` and `verify` gate on model, codename, build prefix, API level and fingerprint. Unmatched devices are never touched. |
| **Never-remove list** | Profile validation fails if `remove` intersects `core_keep`, if `protected` isn't a subset of `remove`, if a package name is malformed, if a URL isn't http(s), or if a component name is malformed. |
| **Snapshot first** | Every `apply --yes` that changes something writes `state.json` + `plan.txt` (with per-package rollback commands). `twin` backs up the target's existing app data before overwriting it. |
| **No exploit binaries** | `root` runs an upstream GhostLock checkout that you built. Firebreak never calls preloader/LK/downgrade paths. |
| **The 25-second flush wait** | After package changes Firebreak runs `sync` and waits (default 25 s, `--flush-wait`) before anything else. Fire OS's PackageManager writes `package-restrictions.xml` lazily (~10 s); rebooting sooner can resurrect packages. |
| **Scripts are pushed, not quoted** | Root work is written to a script, pushed to `/data/local/tmp/firebreak-*.sh`, run via `su -c "sh …"` and removed afterwards. Package names are regex-validated before they enter a script. |
| **Trust results, not exit codes** | Installs check for `Success` and the expected `versionName`; settings are read back; uninstalls parse per-package results; `verify` asserts the end state through `dumpsys`/resolvers/settings. |
| **Never guess package names** | `twin` reads packages, versions and paths from the source device. (During the manual process `com.nx.video.player` turned out to be HB Video Player, not Nuvio — Nuvio is `com.nuvio.tv`.) |
| **No downgrades** | `apps` and `twin` don't downgrade apps; version drift is reported, not forced. |
| **No silent changes** | The terminal shows the plan first. With `--json`, output stays machine-readable. |

### Honest limits

- **Build-specific.** The profile targets Fire OS 6.7.1.1 / NS6711.5908 on `mantis`. Other builds need their own profile JSON — run `firebreak scan`, copy the profile, adjust, and validate with `firebreak plan`.
- **Temporary root is flaky.** GhostLock may need a retry; Firebreak waits and reports clearly, but cannot make the exploit more reliable.
- **Not every "protected" list is universal.** A package that uninstalls as shell on one build may need root on another. If a shell uninstall fails, Firebreak reports it; re-run `apply` under live root.
- **No Pi-hole/DNS automation.** Network-level blocking is outside Firebreak's scope.
- **App availability is regional.** Beeb replaces BBC iPlayer (UK). tvOS Launcher and the other apps are third-party projects with their own licences and behaviour.
- **No warranty.** See [LICENSE](LICENSE). You are responsible for your device, your account and your local law.

## Twinning Sticks

`firebreak twin` makes a second Stick match the first *by reading the first one*, not from a list:

```sh
# Dry run: shows missing apps, version drift, and what data would move
firebreak twin -s 192.168.1.50:5555 -d 192.168.1.51:5555 \
  --exclude com.example.personalapp --data com.nuvio.tv,com.techgenius.tvoslauncher

# Apply (root must be live on BOTH Sticks for --data)
firebreak twin -s 192.168.1.50:5555 -d 192.168.1.51:5555 \
  --exclude com.example.personalapp --data com.nuvio.tv,com.techgenius.tvoslauncher --yes --reboot
```

- **Apps**: for each third-party app missing on the target, Firebreak runs `pm path` on the source, pulls the APK (or all splits), installs it on the target, and compares `versionName`. Apps installed at different versions are reported as drift and left alone.
- **Data** (`--data`): tars only `shared_prefs`, `files`, `no_backup` and `databases` — never `cache`, `code_cache` or `lib`. Nuvio's data directory is ~1.6 GB, almost all cache; its real state is ~8 MB. The target's existing data is backed up locally first. On restore, Firebreak looks up the target's own uid (`dumpsys package <pkg> | grep userId=`), `chown -R`, `chmod 700` and runs `restorecon -RF`. It refuses to restore a 0-byte archive.
- **Why not `adb backup`?** It needs on-device confirmation, produces 0-byte files on these devices, and doesn't give you control over ownership or SELinux labels.

More detail: [`docs/twinning.md`](docs/twinning.md).

## How it works

```
internal/adb       thin adb wrapper (run, shell, push/pull, devices, quote)
internal/profile   embedded JSON profiles + validation + device matching
internal/device    read-only live state: getprop, pm lists, dumpsys parse, settings, resolvers
internal/engine    plan → apply (settings, debloat, components, home) → root → apps → twin → verify
internal/bundled   embedded Firebreak TV Settings hub APK
internal/cli       commands, flags, serial selection, exit codes
```

- **Plan** = live state vs profile: packages still present (split shell-safe vs protected), settings that differ, missing required apps, home/Settings resolver mismatches.
- **Apply** is idempotent: it re-scans, re-plans and only acts on differences. On an already-clean Stick it prints *"Device already matches the profile. Nothing to do."* and writes nothing.
- **Verify** performs 9 checks and fails on any of: profile mismatch, any listed package present, more than 62 Amazon packages enabled, wrong settings, Settings not resolving to the hub, wrong home, missing required app. Live temporary root and unconfirmed ADB-over-network are warnings.
- **Exit codes**: `0` success / all checks pass, `1` error or failed verification, `2` usage problem, `130` interrupted.

More: [`docs/how-it-works.md`](docs/how-it-works.md) · [`docs/profiles.md`](docs/profiles.md).

## Repository layout

```
.
├── main.go
├── internal/                 # Go packages (see above)
├── apps/tv-settings-hub/     # source of the bundled hub APK (com.kj.fstvsettings)
├── assets/                   # logo, banner, terminal demo (SVG)
├── docs/                     # how-it-works, profiles, twinning, FAQ
├── site/                     # GitHub Pages landing page
├── .github/workflows/        # ci.yml, release.yml, pages.yml
├── Makefile
├── SECURITY.md · CONTRIBUTING.md · CHANGELOG.md · LICENSE
```

## Development

```sh
make build          # ./bin/firebreak
make test           # unit tests (no device needed)
make vet            # go vet
make fmt            # gofmt -w .
make live-test      # FIREBREAK_TEST_SERIAL=<ip:5555> go test ./internal/engine -run TestLiveVerify -v
```

CI runs `gofmt -l`, `go vet ./...`, `go test ./...` and a build on Linux, macOS and Windows. Releases are built from `v*` tags with checksums.

## Documentation

- [How it works](docs/how-it-works.md) — phases, parsing, safety rails, the flush-delay gotcha
- [Profiles](docs/profiles.md) — schema, validation, writing a profile for another build
- [Twinning](docs/twinning.md) — app and data migration in detail
- [FAQ](docs/faq.md) — Alexa, iPlayer/Beeb, Tailscale, recovery/rollback, "is it safe?"
- [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

## Credits

- [GhostLock](https://github.com/R0rt1z2/GhostLock) by R0rt1z2 — temporary root for `mantis`; not bundled, not modified.
- [tvOS Launcher](https://github.com/techgenius1/tvOS-Launcher) by techgenius1 — home screen.
- [Beeb](https://github.com/blaze237/beeb-android) by blaze237 — BBC iPlayer for Fire TV without the Amazon App Store.
- F-Droid, Aurora Store, SmartTube, Nuvio and Tailscale belong to their respective authors; Firebreak only points at their official release URLs.

## Licence

[MIT](LICENSE) © 2026 Kian. Firebreak contains no Amazon proprietary code or APKs.
