# How Firebreak works

Firebreak is mostly orchestration around `adb`, built on three habits that came out of doing this by hand on two Fire TV Stick 4K units and getting things wrong the first time:

1. **Look before touching.** Every command starts from a live scan; nothing is typed from memory.
2. **Change only the difference.** Phases are idempotent; an already-clean device gets "Nothing to do".
3. **Prove the end state.** `verify` asserts the result through Android's own tools and exits non-zero on failure.

```
scan ─▶ plan ─▶ apply (settings, debloat, components, home) ─▶ apps ─▶ root ─▶ apply ─▶ reboot ─▶ verify
                                     twin (apps + data) ─────────────────────────────────────┘
```

## 1. Scan (`internal/device`)

Read-only. The whole snapshot is one `State` JSON object (written by `scan -o` or `scan --json`).

| Fact | Source | Notes |
|---|---|---|
| Model, device, product, build display, incremental, fingerprint, Android release, API, ABI, ADB TCP port | one `getprop` call | parsed in Go from `[key]: [value]` lines |
| Kernel | `uname -r` | |
| Enabled / disabled packages | `pm list packages -e` / `-d` | sorted; disabled packages don't appear in `-e` |
| Third-party apps | `pm list packages -3` | enriched from `dumpsys package` |
| Version, version code, uid, code path | `dumpsys package` | parsed in Go; **the first occurrence wins**, because `dumpsys` repeats hidden system packages at the end |
| Profile settings | one batched `settings get` script | each value is preceded by an `@@namespace/key` marker, values of `null` become unset |
| Settings & Home resolvers | `cmd package resolve-activity --brief` | output is parsed in Go, taking the last line matching `pkg/.Class` |
| Temporary root | `su -c id` | live when output starts with `uid=0` |
| `adb_enabled` | `settings get global adb_enabled` | |

**Quirk: toybox `tail -1` is unreliable on Fire OS 6** — it printed both lines of `resolve-activity` output. Firebreak never pipes resolver output through `tail`; it filters lines in Go.

## 2. Plan (`internal/engine/plan.go`)

`BuildPlan` diffs the live state against the profile:

- **Profile match** — model, device, build prefix, API, fingerprint substring.
- **Packages** — each entry in `remove` that is still present (enabled *or* disabled) is split into:
  - `remove` — not protected; Firebreak uninstalls it as the ADB shell user.
  - `remove_root` — protected; needs a live temporary-root session.
  - Entries not present are counted as `already_gone`.
- **Settings** — any desired value that differs from the live value (missing counts as differing).
- **Apps** — required `core_apps` not installed (`apps_missing`); optional/suggested apps not installed are informational only.
- **Home** — desired `home_activity` differs from the live resolver, and the launcher package is installed.
- **Components** — each `disable_components` entry whose package is present and which is not listed under `disabledComponents:` in `dumpsys package <pkg>`.
- **User disables** — `extra_user_disables` whose package is present.

`plan --json` emits the plan (including the state snapshot). `plan` never writes to the device.

## 3. Apply (`internal/engine/apply.go`)

`apply` without `--yes` is a dry run: it scans, plans, renders and stops. With `--yes`:

1. **Refuse on mismatch.** If the profile does not match, nothing runs.
2. **Nothing to do?** If the plan is empty, it stops here — no snapshot directory, no writes.
3. **Snapshot.** Writes `<backup-dir or auto>/state.json` and `plan.txt` (the plan plus `cmd package install-existing --user 0 <pkg>` rollback hints). `--no-backup` skips this.
4. **settings** — `settings put <namespace> <key> <value>`, then reads the value back with `settings get`. Values are shell-quoted unless they only contain `[A-Za-z0-9._-:/+]`.
5. **debloat**
   - *No live root:* each non-protected package is removed with `pm uninstall --user 0 <pkg>`. Output must contain `Success`.
   - *Live root:* all remaining packages (shell-safe + protected) go into one script pushed to `/data/local/tmp/firebreak-<rand>.sh` and executed as `su -c 'sh <path>'`. The script prints `@@uninstall <pkg>` before each `pm uninstall --user 0 <pkg> 2>&1 | tail -1`; Go parses the marked blocks. The script is removed afterwards.
6. **components** (root only) — `pm disable <component>` and `pm disable-user --user <n> <pkg>` from the same marked-script mechanism.
7. **home** — `cmd package set-home-activity --user 0 <activity>`.
8. **flush wait** — if anything changed: `sync`, then wait `--flush-wait` (default **25 s**). This is not cosmetic; see below.
9. **optional reboot** — `--reboot` reboots and waits for adb to return. Without it, Firebreak tells you to reboot yourself.

Items that need root but had no live root are listed under **skipped** with the exact next commands. Failures are listed per item and make the command exit 1.

### The flush-delay gotcha

Fire OS's `PackageManagerService` delays writing `package-restrictions.xml` by roughly ten seconds. Rebooting right after `pm uninstall --user 0` / `pm disable-user` can lose the change: the package comes back on the next boot (in the original run, `com.amazon.venezia` kept returning). Firebreak always runs `sync` and waits 25 seconds after package changes before reporting success or rebooting. You can lengthen it with `--flush-wait`; shortening it is not recommended.

### Success parsing

Root script results are judged by `outputOK`: any output containing `failure`, `error`, `exception`, `not found`, `cannot`, `denied`, `unknown package`, `unknown component`, `does not exist`, `aborted` or `illegal` is a failure; an uninstall additionally must contain `Success`; component/user-disable calls must produce some output. Per-item results are shown in the summary.

## 4. Root (`internal/engine/root.go`)

Firebreak bundles **no exploit**. `root`:

1. refuses to run without `--ghostlock-dir`; requires `root.sh` inside it;
2. runs `sh root.sh 15` with `ADB=adb` and `ANDROID_SERIAL=<target>` in the environment, streaming output, under `--timeout` (default 10 min);
3. polls `su -c id` every 2 s for up to `--wait` (default 60 s);
4. reports success (uid 0 until the next reboot) or a clear "GhostLock is flaky — wait and retry" error.

Firebreak never invokes GhostLock's preloader, LK or downgrade (kamakiri) paths. If you already have root live, `root` says so and exits 0.

Build GhostLock for `mantis` yourself:

```sh
git clone --depth 1 --branch 4.4 https://github.com/R0rt1z2/GhostLock.git
cd GhostLock && PROJECT=mantis ./makedist.sh
# dist/ghostlock-mantis-v1.3.0/root.sh
```

## 5. Apps (`internal/engine/apps.go`)

- Required `core_apps` are installed unless already present; `--optional` adds optional core apps and `suggested_apps`; `--only pkg1,pkg2` selects specific packages; `--reinstall` installs even if present.
- The Firebreak hub (`com.kj.fstvsettings`) is **embedded in the binary** (source in `apps/tv-settings-hub/`) and written to a temp file for `adb install -r`.
- Other apps are downloaded only from their profile URL when it is a direct `.apk` link (https, ≤ 400 MB, non-trivial size). Release-page URLs (for example SmartTube) are reported under **manual** with the exact `adb install` command instead of scraping pages.
- `INSTALL_FAILED_VERSION_DOWNGRADE` is reported as a failure with an explanation — Firebreak does not downgrade.
- Everything is installed with `adb -s <serial> install -r <file>`; success requires `Success` in the output.

## 6. Twin (`internal/engine/twin.go`)

See [`twinning.md`](twinning.md).

## 7. Verify (`internal/engine/verify.go`)

| # | Check | Fails when | Severity |
|---|---|---|---|
| 1 | profile match | any match field differs | fail |
| 2 | removal list | any `remove` package is present (enabled or disabled) | fail |
| 3 | Amazon package ceiling | more than `expect.amazon_enabled_max` (62) `com.amazon.*` packages are enabled | fail |
| 4 | privacy settings | any profile setting differs | fail |
| 5 | Settings hub | `android.settings.SETTINGS` does not resolve to `settings_activity` | fail |
| 6 | Home screen | `HOME` does not resolve to `home_activity` | fail |
| 7 | required apps | a `required` core app is not enabled | fail |
| 8 | temporary root | live `su` | **warning** (reboot to drop it) |
| 9 | ADB over network | not confirmed (`adb_enabled=1` or TCP port 5555) | **warning** |

Exit code: `0` when no check fails, `1` otherwise. `verify --json` returns the same data as `{"device":…, "profile":…, "checks":[…], "pass":n, "warn":n, "fail":n, "ok":bool}`.

## Notes and quirks collected along the way

- **UIDs differ per device.** Never restore numeric ownership across Sticks; Firebreak always looks up the target's own uid and runs `restorecon -RF`.
- **Zero-byte pushes happen** if a device reboots mid-transfer (the flaky root session). Both `tar` and restore verify on-device/on-disk sizes before trusting an archive.
- **`com.amazon.dcp` is excluded from `remove`.** One of my Sticks kept it, the other had it removed, and both behave the same for Alexa and account features. Keeping it is the choice that can't go wrong; the DCP contract libraries, IMP and identity packages stay in `core_keep` either way.
- **Version drift is normal.** The two test Sticks had different SmartTube (32.80 vs 32.99), ITV, Netflix and Disney+ versions. Twin reports drift and leaves apps alone; it never forces a downgrade.
- **Settings hub order.** Install the hub before disabling the dummy Settings handler. The documented order (apply → apps → root → apply) guarantees `android.settings.SETTINGS` never points at nothing.
- **`firebreak` ignores stray devices on purpose.** With more than one adb device online you must pass `-s`. The only exception is `twin`, which always needs both `-s` and `-d`.
- **`adb backup` is not used.** It needs on-device confirmation and produced 0-byte files on these devices.
