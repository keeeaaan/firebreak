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

Firebreak is a Go CLI for taking a stock Fire TV Stick 4K (1st gen) and getting Amazon's store, ads, telemetry and updaters off it, without breaking Alexa, the remote, the keyboard or the apps you actually watch.

I wrote it after doing the same job twice by hand on two `mantis` Sticks (Fire TV Stick 4K, Fire OS 6.7.1.1, build NS6711.5908). The second run made it obvious what was worth handing to a program: reading the Stick before touching it, the list of packages that must never be removed, the wait before rebooting, and the checks at the end. The first run is what made the mistakes obvious. Some of those are mentioned below.

Nothing changes on your Stick until you pass `--yes`. It reads before it writes, checks what actually happened instead of trusting exit codes, and `verify` exits non-zero if the Stick didn't end up how it should.

> [!IMPORTANT]
> This is for Sticks you own. It removes Amazon software for user 0 and gets temporary root through a third-party exploit (GhostLock) that you build yourself. That can void your warranty and won't be Amazon's favourite thing. If that bothers you, don't run it. If you do, read [The guard rails](#the-guard-rails) first; nothing else here is hidden.

---

## What it gets rid of

- **111 Amazon packages** for user 0: the App Store, OTA updates, Remote Device Management, telemetry and metrics, crash uploaders, ad services, shopping, onboarding, the stock launcher and the stock Settings stub. 60 of them go over plain ADB. The other **51 are protected** and only move while temporary root is live.
- **Nine privacy settings**: a reserved non-zero ad ID (`…0001`), ad tracking limited for Amazon and non-Amazon, interest-based ads, ACR and Wi-Fi scanning off, Private DNS off. The ad ID is deliberately not zeroed: `AdvertisingIdManagerService` sees nulls or all zeros and happily generates a fresh UUID, which is the opposite of what you want.
- **The home screen and the Settings button**: tvOS Launcher becomes home, and a tiny bundled Settings hub (`com.kj.fstvsettings`) catches `android.settings.SETTINGS` once the stock handler is disabled. Beeb stands in for BBC iPlayer, which gives up the moment the App Store is gone.
- **A second Stick**: `twin` reads the first Stick, pulls the APKs off it, and with temporary root on both moves the app state across too (prefs, files, databases; no cache), re-owned to the second Stick's own uid with `restorecon`.
- **A way to check**: nine checks at the end that go through `dumpsys`, the package manager and `settings`, plus a non-zero exit code if something didn't stick.

**What stays:** Alexa (Vizzini), account and identity (IMP, the DCP libraries and auth), the remote and keyboard, Bluetooth, the Settings core, WebView, the framework providers and YouTube. That list lives in the profile as `core_keep`, and the profile refuses to load if any of it also appears in `remove`. It's a promise the loader enforces, not a convention.

<p align="center">
  <img src="assets/demo.svg" alt="firebreak verify output: all nine checks pass" width="100%">
</p>

## Install

Grab the binary for your platform from [Releases](https://github.com/keeeaaan/firebreak/releases): Linux (amd64, arm64, armv7), macOS and Windows (amd64, arm64). Put it somewhere on your `PATH`. You'll also need `adb` from [Android platform-tools](https://developer.android.com/tools/releases/platform-tools).

Prefer to build it yourself? Go 1.22 or newer, nothing outside the standard library:

```sh
git clone https://github.com/keeeaaan/firebreak.git
cd firebreak
make build            # -> ./bin/firebreak

# or
go install github.com/keeeaaan/firebreak@latest
```

## Quick start

```sh
# On the Stick: Settings → My Fire TV → Developer options → ADB debugging ON.
# Note the Stick's IP; it's on the same screen.

firebreak connect 192.168.1.50:5555
firebreak scan   -s 192.168.1.50:5555 -o before.json   # read-only snapshot
firebreak plan   -s 192.168.1.50:5555                  # what would change; nothing does

firebreak apply  -s 192.168.1.50:5555 --yes            # privacy settings + the 60 ADB-safe uninstalls
firebreak apps   -s 192.168.1.50:5555 --yes            # hub (bundled), tvOS Launcher, Beeb, F-Droid, Aurora

# Temporary root, via a GhostLock build you made yourself (next section)
firebreak root   -s 192.168.1.50:5555 --ghostlock-dir ~/GhostLock/dist/ghostlock-mantis-*

firebreak apply  -s 192.168.1.50:5555 --yes            # the 51 protected ones, Settings handler, home
# this one waits 25 s after changing packages so Fire OS has time to write package-restrictions.xml

# Reboot the Stick, give it ~20 s, then make it prove itself:
firebreak verify -s 192.168.1.50:5555                  # exit 0 = all checks pass
```

`192.168.1.50` is a placeholder; use your Stick's address. `-s` can be left off when exactly one device is connected. Firebreak never reboots anything unless you add `--reboot`.

### Temporary root (GhostLock)

There's no exploit in this repo, and I'd like to keep it that way. `firebreak root` is a thin wrapper around [GhostLock](https://github.com/R0rt1z2/GhostLock) by R0rt1z2: it runs `root.sh` from a build you made, polls `su -c id` until it gets uid 0, and tells you plainly if it doesn't. GhostLock is flaky. Retries are normal.

```sh
git clone --depth 1 --branch 4.4 https://github.com/R0rt1z2/GhostLock.git
cd GhostLock && PROJECT=mantis ./makedist.sh    # needs the Android NDK (ANDROID_NDK_HOME or ANDROID_NDK_ROOT)
# -> dist/ghostlock-mantis-v1.3.0/root.sh
```

Then point Firebreak at that directory:

```sh
firebreak root -s <serial> --ghostlock-dir <that directory>
```

Root lasts until the next reboot. When you're done with it, reboot; `verify` will confirm it's gone.

One thing worth saying out loud: GhostLock's repo also contains preloader, LK and downgrade scripts (kamakiri). Firebreak never calls them, but they're in the same checkout, so don't go exploring. That's where Sticks get bricked.

## Commands

Ten subcommands, and the last column tells you whether it can touch your Stick.

| Command | What it does | Changes the device? |
|---|---|---|
| `firebreak devices` | List adb devices | No |
| `firebreak connect <ip[:port]>` | `adb connect` (default port 5555) | No |
| `firebreak scan [-o FILE] [--json]` | Snapshot: props, packages, third-party apps + versions, settings, resolvers, root state | No |
| `firebreak plan [--json]` | The exact diff between the device and the profile | No |
| `firebreak apply [--yes]` | Settings, uninstall/disable, home; snapshot first; flush wait after changes | Only with `--yes` |
| `firebreak root --ghostlock-dir DIR` | Run your GhostLock build and wait for uid 0 | Temp root until reboot |
| `firebreak apps [--yes] [--optional] [--only PKG]` | Install profile apps (hub embedded; others from official URLs); never downgrades | Only with `--yes` |
| `firebreak twin -s SRC -d DST [--data PKG,...] [--yes]` | Copy missing apps from the source and optionally migrate app state | Dry run without `--yes` |
| `firebreak verify [--json]` | Check the live device against the profile; exit 1 on failure | No |
| `firebreak profile [list\|show ID]` | Inspect the embedded profile (`--profile-file PATH` for your own) | No |

Common flags: `-s, --serial`, `--profile <id>` (default `mantis-ns6711`), `--profile-file <path>`, `--no-color` (or `NO_COLOR=1`).

`apply` takes `--phases settings,debloat,components,home`, `--flush-wait 25s`, `--reboot`, `--backup-dir DIR` and `--no-backup`.
`twin` takes `--no-apps`, `--exclude PKG,...`, `--data PKG,...`, `--reboot` and `--backup-dir DIR`.

## What changes on your Stick

Profile `mantis-ns6711` matches model `AFTMM`, device `mantis`, build `NS6711*`, API 25 and a fingerprint containing `Amazon/mantis/mantis`. Anything else and `apply` walks away; `verify` fails the profile check.

| Area | Change |
|---|---|
| Amazon packages | 111 uninstalled for user 0 (51 of them need temp root). Afterwards: **61–62 Amazon packages enabled** (ceiling 62): Alexa, account, remote, keyboard, Settings, WebView, providers |
| Privacy settings (9) | `advertising_id` → `00000000-0000-0000-0000-000000000001`, `limit_ad_tracking=1`, `amz_limit_ad_tracking=1`, `non_amz_limit_ad_tracking=1`, `interest_based_ads=0`, `setting.com.amazon.tv.acr.enabled=0`, `wifi_scan_always_enabled=0`, `private_dns_mode=off`, `advertisingIdApp:advertisingId:value` → the same UUID |
| Settings hub | `com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler` disabled under temp root → `android.settings.SETTINGS` resolves to `com.kj.fstvsettings/.SettingsHubActivity` |
| Child-profile ads | `com.amazon.hybridadidservice` disabled for user 10 |
| Home | `com.techgenius.tvoslauncher/.MainActivity` set as home |
| Apps | Required: Firebreak TV Settings hub (bundled), tvOS Launcher v2.5.0, Beeb (Fire TV fork). Optional: F-Droid, Aurora Store, SmartTube. Suggested: Nuvio, Tailscale (1.44.0 on API 25) |

The whole thing is [one JSON file](internal/profile/profiles/mantis-ns6711.json); `firebreak profile show` prints it. The short version of `core_keep` (30 packages): `com.amazon.vizzini` and `.ftvcds`, `com.amazon.alexa.datastore.app`, `com.amazon.imp`, the DCP contract libraries, `com.amazon.identity.auth.device.authorization`, `com.amazon.mvpdauth`, `com.amazon.dpcclient`, `com.amazon.fireinputdevices`, `com.amazon.autopairservice`, `com.amazon.tv.ime`, the Bluetooth packages, `com.amazon.tv.settings.v2` and `.core`, WebView, the provider packages and YouTube.

About `com.amazon.dcp`: I left it installed on purpose. One Stick had it removed and the other didn't, and I couldn't tell them apart afterwards. Alexa and sign-in worked either way. Leaving it alone is the choice that can't break anything.

## The guard rails

| Guard | What it means in practice |
|---|---|
| **Nothing changes without `--yes`** | `apply`, `apps` and `twin` show you the plan and stop. `scan`, `plan` and `verify` never write to the Stick. |
| **Wrong Stick? It won't run** | Model, codename, build prefix, API level and fingerprint all have to match the profile. `verify` fails if they don't. |
| **`core_keep` is enforced** | A profile won't load if `remove` overlaps `core_keep`, if `protected` isn't a subset of `remove`, if a package or component name looks off, or if an app URL isn't http(s). |
| **Snapshot first** | Any `apply --yes` that's about to change something writes `state.json` and `plan.txt` (with per-package rollback commands) before it touches the Stick. `twin` backs up the target's app data before overwriting it. |
| **Root work is a pushed script** | No `su -c` string-building. The root phase writes a script, pushes it to `/data/local/tmp/firebreak-*.sh`, runs it and deletes it. Package names are validated before they go anywhere near it. |
| **The 25-second wait** | After package changes Firebreak runs `sync` and waits 25 seconds (`--flush-wait`) before it reports success or reboots. Fire OS writes `package-restrictions.xml` about ten seconds late; reboot before then and packages come back. The App Store did exactly that on my first pass. |
| **It checks results, not exit codes** | Installs have to print `Success` and show the expected version; settings are read back with `settings get`; uninstalls are parsed package by package; `verify` asserts the end state. |
| **No guessed package names** | `twin` reads packages, versions and APK paths from the source Stick. During the manual run I'd written `com.nx.video.player` down as Nuvio; it's actually HB Video Player. Nuvio is `com.nuvio.tv`. That's the sort of thing this avoids. |
| **No downgrades** | `apps` and `twin` report version differences and leave them alone. |

### Where it stops

- **One build.** `mantis-ns6711` is for Fire OS 6.7.1.1 / NS6711.5908. Another build needs its own profile, made from a `firebreak scan` and checked with `firebreak plan`. I'd rather refuse than guess.
- **GhostLock is flaky.** Firebreak waits and tells you what it sees; it can't make the exploit more reliable. If it fails, let the Stick settle, check `adb devices` and try again.
- **"Protected" isn't universal.** A package that came off as shell on one build may need root on another. `apply` reports what didn't move; run it again with root live.
- **No network blocking.** Pi-hole, DNS and firewall rules are your side of the fence. Firebreak only deals with what's on the Stick.
- **Apps are regional and third-party.** Beeb is a UK thing; drop it from your profile copy if it isn't for you. tvOS Launcher, Beeb, F-Droid, Aurora, SmartTube, Nuvio and Tailscale have their own maintainers, licences and quirks.
- **No warranty.** It's MIT, and it's your Stick.

## Twinning Sticks

`firebreak twin` copies one Stick's setup onto another by looking at the first Stick, not by trusting a list typed from memory.

```sh
# Dry run: what's missing, what differs, what data would move
firebreak twin -s 192.168.1.50:5555 -d 192.168.1.51:5555 \
  --exclude com.example.personalapp --data com.nuvio.tv,com.techgenius.tvoslauncher

# Do it (temporary root must be live on both Sticks for --data)
firebreak twin -s 192.168.1.50:5555 -d 192.168.1.51:5555 \
  --exclude com.example.personalapp --data com.nuvio.tv,com.techgenius.tvoslauncher --yes --reboot
```

**Apps.** For each app on the source that the target doesn't have (and that isn't excluded), Firebreak runs `pm path` on the source, pulls the APK or splits off it, installs them on the target and compares `versionName`. My two Sticks ended up on different Netflix, Disney+, ITV and SmartTube builds; those are reported as drift and left alone.

**Data.** `--data` tars `shared_prefs`, `files`, `no_backup` and `databases`, and nothing else. Nuvio's data directory is about 1.6 GB, but almost all of that is cache; the real state is around 8 MB. The target's existing data is tarred and pulled as a backup first. On the way back in, Firebreak looks up the target's own uid, extracts, runs `chown -R` and `chmod 700`, then `restorecon -RF`. UIDs don't match between Sticks (Nuvio was 10219 on one and 10060 on the other), so copying ownership across would have been useless. A zero-byte archive, which happens when a flaky root session drops mid-transfer, is a failure and is never restored.

**Why not `adb backup`?** It wants a confirmation tap on the TV, produced 0-byte files on these Sticks, and gives you no say over ownership or SELinux labels. Not worth the bother.

What actually came across, and the rest of the details: [`docs/twinning.md`](docs/twinning.md).

## How it works

```
internal/adb       thin adb wrapper (run, shell, push/pull, devices, quote)
internal/profile   embedded JSON profiles + validation + device matching
internal/device    read-only live state: getprop, pm lists, dumpsys parse, settings, resolvers
internal/engine    plan → apply (settings, debloat, components, home) → root → apps → twin → verify
internal/bundled   embedded Firebreak TV Settings hub APK
internal/cli       commands, flags, serial selection, exit codes
```

- **Plan** is live state minus profile: packages still present (split into shell-safe and protected), settings that differ, missing required apps, wrong Settings or home resolver.
- **Apply** is idempotent. It re-scans, re-plans and only acts on the difference. Run it on a clean Stick and it says *"Device already matches the profile. Nothing to do."* and writes nothing.
- **Verify** runs the nine checks and fails on a profile mismatch, any listed package still present, more than 62 enabled Amazon packages, a wrong setting, Settings not resolving to the hub, the wrong home, or a missing required app. Live temporary root and unconfirmed ADB-over-TCP are warnings, not failures.
- **Exit codes:** `0` fine, `1` error or failed verification, `2` usage, `130` interrupted.

More: [`docs/how-it-works.md`](docs/how-it-works.md) · [`docs/profiles.md`](docs/profiles.md).

## Repository layout

```
.
├── main.go
├── internal/                 # Go packages (see above)
├── apps/tv-settings-hub/     # source of the bundled hub APK (com.kj.fstvsettings)
├── assets/                   # logo, banner, terminal demo
├── docs/                     # how-it-works, profiles, twinning, FAQ
├── site/                     # GitHub Pages landing page
├── .github/workflows/        # ci.yml, release.yml, pages.yml
├── Makefile
├── SECURITY.md · CONTRIBUTING.md · CHANGELOG.md · LICENSE
```

## Development

```sh
make build          # ./bin/firebreak
make test           # unit tests, no device needed
make vet            # go vet
make fmt            # gofmt -w .
make live-test      # FIREBREAK_TEST_SERIAL=<ip:5555> go test ./internal/engine -run TestLiveVerify -v
```

CI runs `gofmt`, `go vet`, `go test` and a build on Linux, macOS and Windows. Releases are built from `v*` tags with checksums.

## Documentation

- [How it works](docs/how-it-works.md): phases, parsing, the flush-delay business
- [Profiles](docs/profiles.md): schema, validation, writing one for another build
- [Twinning](docs/twinning.md): apps and app data in detail
- [FAQ](docs/faq.md): Alexa, iPlayer and Beeb, Tailscale, rollback, "will it brick my Stick?"
- [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

## Credits

GhostLock by [R0rt1z2](https://github.com/R0rt1z2/GhostLock) is the clever bit: temporary root for `mantis`, not bundled and not modified. [tvOS Launcher](https://github.com/techgenius1/tvOS-Launcher) by techgenius1 is the home screen. [Beeb](https://github.com/blaze237/beeb-android) by blaze237 is BBC iPlayer for Fire TV without the App Store. F-Droid, Aurora Store, SmartTube, Nuvio and Tailscale belong to their authors; Firebreak just points at their release pages.

## Licence

[MIT](LICENSE) © 2026 Keeeaaan. There's no Amazon code or APK in here.
