# Changelog

All notable changes to Firebreak are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [Semantic Versioning](https://semver.org/).

## [0.1.0] — 2026-12-24

First public release. Built from a manual de-Amazoning procedure that was run on two Fire TV Stick 4K (1st gen, `mantis`) units.

### Added

- **Profile `mantis-ns6711`** for Fire TV Stick 4K (1st gen) on Fire OS 6.7.1.1 / NS6711.5908, Android 7.1.2 (API 25): 111 Amazon packages to remove for user 0 (60 shell-safe, 51 protected), a 30-package `core_keep` list, 9 privacy settings, component/user disables, home and Settings resolver expectations, core and suggested apps.
- **`scan`** — read-only snapshot (props, enabled/disabled/third-party packages with versions and uids, profile settings, Settings/Home resolvers, live root state) as human output, JSON, or `-o FILE`.
- **`plan`** — dry-run diff against the profile, with `--json`.
- **`apply`** — idempotent phases (`settings`, `debloat`, `components`, `home`), snapshot (`state.json` + `plan.txt`) before changes, marked root scripts pushed to `/data/local/tmp`, settings read-back, `sync` + 25 s flush wait, optional `--reboot`.
- **`root`** — opt-in orchestration of a user-built [GhostLock](https://github.com/R0rt1z2/GhostLock) checkout (`root.sh`), polls `su -c id`; ships no exploit binaries and never invokes preloader/LK/downgrade paths.
- **`apps`** — installs required core apps; the Firebreak TV Settings hub is embedded in the binary; other apps only from direct `https://…apk` URLs in the profile; release pages are reported for manual install; no downgrades.
- **`twin`** — copies missing third-party apps from a source Stick (APKs via `pm path` + `adb pull`, splits via `install-multiple`), reports version drift, and migrates app state (`shared_prefs`, `files`, `no_backup`, `databases`) with target-uid ownership and `restorecon`, after backing up the target's existing data.
- **`verify`** — 9 checks with `--json` and exit code 1 on failure: profile match, removal list, Amazon package ceiling, privacy settings, Settings hub resolver, home resolver, required apps, temporary root (warning), ADB over TCP (warning).
- **`profile`, `devices`, `connect`, `version`, `help`** commands; `--profile-file` for custom profiles; `NO_COLOR` / `--no-color`.
- **Firebreak TV Settings hub** source and bundled APK (`com.kj.fstvsettings`).
- Docs: README, how-it-works, profiles, twinning, FAQ, security policy, contributing guide.
- Assets: logo, banner and terminal demo SVG; GitHub Pages landing page.
- CI (Linux/macOS/Windows), release workflow for linux/darwin/windows amd64/arm64/armv7 with checksums, Pages deployment.
- Unit tests for profile validation/matching, dumpsys/getprop/fingerprint parsing, root-script marker parsing and output classification; opt-in live verification test (`FIREBREAK_TEST_SERIAL`).

### Verified

- `firebreak verify` passes 9/9 checks on both reference Sticks (61 and 62 Amazon packages enabled, limit 62).
- `apply --yes` on an already-clean Stick reports “Nothing to do” and writes no snapshot.
- `apps --yes --only com.kj.fstvsettings --reinstall` installs the embedded hub.
- `twin` dry runs on both directions report missing apps, version drift and data plan without changing anything.
- `go test ./...` and the live `TestLiveVerify` pass.
