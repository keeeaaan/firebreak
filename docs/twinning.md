# Twinning Sticks

`firebreak twin -s <source> -d <target>` makes the target's third-party apps (and optionally app data) match the source. It is how a second Fire TV Stick went from a manual clone to the same home screen, icon order, widgets and Continue Watching list as the first.

## Dry run first

```sh
firebreak twin -s 192.168.1.50:5555 -d 192.168.1.51:5555 \
  --data com.nuvio.tv,com.techgenius.tvoslauncher
```

The dry run scans both Sticks read-only and prints:

- third-party app counts on each side;
- apps to copy, with the source's version;
- **version drift** — apps present on both sides with different versions (reported, never changed);
- app data that would be migrated, and whether temporary root is live on both Sticks.

Nothing changes without `--yes`.

## Apps

For every third-party app on the source that is not present on the target (and not listed in `--exclude`):

1. `pm path <pkg>` on the source — collects the base APK and any splits.
2. Pulls them to a temp directory with `adb pull`.
3. `adb -s <target> install -r <apk>` (or `install-multiple -r` for splits).
4. Reads `versionName` back from the target and compares it with the source's.

APKs always come from the source Stick — never from the internet — so "same as the other Stick" is literally true. Apps in `--exclude` are skipped entirely (for example a work app you don't want copied).

Version drift is normal. In testing, one Stick had SmartTube 32.99, a newer Netflix, Disney+ and ITV build than the other. Firebreak does not sync versions and never downgrades (`INSTALL_FAILED_VERSION_DOWNGRADE` is refused on these devices even with `-d`).

## App data (`--data`)

Data migration needs **live temporary root on both Sticks**:

```sh
firebreak root -s 192.168.1.50:5555 --ghostlock-dir <built GhostLock dir>   # source
firebreak root -s 192.168.1.51:5555 --ghostlock-dir <built GhostLock dir>   # target
firebreak twin -s 192.168.1.50:5555 -d 192.168.1.51:5555 \
  --data com.nuvio.tv,com.techgenius.tvoslauncher --yes --reboot
```

> Run the two `root` commands one after the other and keep both sessions fresh — temporary root drops on reboot and GhostLock is flaky. Close any app you are migrating before running twin.

### What is copied

Only state directories, if they exist:

| Directory | Contains |
|---|---|
| `shared_prefs/` | XML preferences (e.g. tvOS Launcher's `home.xml` with icon `order`, wallpaper, widgets; `weather.xml`) |
| `files/` | App files; for Nuvio this includes `datastore/*.preferences_pb` (addon list, plugin settings, watch progress) |
| `no_backup/` | App state not covered by backup (Nuvio's `nuvio-engine/state`) |
| `databases/` | SQLite databases, when an app uses them |

Never copied: `cache/`, `code_cache/`, `lib/` (symlink), and anything outside those four directories. Nuvio's `/data/data/com.nuvio.tv` is about **1.6 GB, almost all cache**; the real state is **~8 MB**. tvOS Launcher's data is roughly 250 KB.

### How it runs

1. **Backup the target first.** The target's current `shared_prefs/files/no_backup/databases` are tarred on-device (as root) and pulled into `<backup-dir>/target-pre-restore/`. `source-state.json` and `target-state.json` are saved alongside.
2. **Tar on the source.** For each package: `am force-stop`, then `tar -cf /data/local/tmp/fb-data-<pkg>.tar shared_prefs files no_backup databases` for the directories that exist. Output is marker lines (`@@tared <pkg>`, `@@missing`, `@@empty`, `@@fail`).
3. **Pull, with a size check.** Firebreak reads `wc -c` on-device and checks the local file. A zero-byte archive is an error — it is never restored.
4. **Push to the target, with a size check.** A 0-byte remote file (a known failure mode when root reboots mid-push) aborts that package.
5. **Restore on the target as root.** One script per run:
   - `am force-stop <pkg>`;
   - `rm -rf` the four state directories;
   - `tar -xf <archive> -C /data/data/<pkg>`;
   - `chown -R <uid>:<uid> /data/data/<pkg>` using the **target's own uid** (read via `dumpsys package <pkg> | grep -o 'userId=[0-9]*'`);
   - `chmod 700 /data/data/<pkg>`;
   - `restorecon -RF /data/data/<pkg>` (falls back to `/system/bin/restorecon`);
   - removes the archive;
   - prints `@@restored <pkg>` or `@@fail <pkg> <reason>`.
6. **Cleanup.** Remote tars and scripts are removed on both Sticks (`rm -f` in `/data/local/tmp`), then `sync`.
7. **Flush wait** only if apps were installed (PackageManager restriction flush). Data-only restores skip the 25 s wait.
8. `--reboot` reboots both Sticks and waits for adb to return.

### Why uid and restorecon matter

UIDs differ per device. In the reference pair, Nuvio was uid 10219 on the source and 10060 on the target; tvOS Launcher was 10124 vs 10214. Restoring numeric ownership from a tar would leave files owned by the wrong app (or nobody), and SELinux labels would be wrong. Hence: extract, then re-own to the target's uid, then relabel. Root is required for all of it.

### What a restore brought across

- **Nuvio:** the same Home as the source — *Continue Watching* progress, Popular rows, addon/source manifests, profiles, Trakt/Simkl and other auth preferences, stream link cache, watched items. The installed addon set lives in `files/datastore/plugin_settings.preferences_pb`; `shared_prefs/addon_manifest_cache.xml` alone listed ~23 addon hosts on the reference Stick.
- **tvOS Launcher:** `shared_prefs/home.xml` holds the exact icon `order`, wallpaper and widget configuration; `weather.xml` held the chosen city. Packages in the saved order that aren't installed (a removed BBC iPlayer, for example) are skipped by the launcher.

The launcher's `files/adb_rsa.*` key pair is copied too if present. It is harmless (device-local ADB keys), but you can exclude it by restricting what you copy if you prefer.

### After restore

Reboot the target (or pass `--reboot`). After boot, the Fire OS "We cannot detect your remote" dialog may briefly cover the screen — press OK on the remote (`input keyevent KEYCODE_DPAD_CENTER`) before checking the home screen. Open the migrated app and confirm it shows the expected data; run `firebreak verify -s <target>` to confirm the target still passes every check.

## Limitations

- **Root on both sides** for `--data`; the command fails clearly if either side lacks uid 0.
- **Downgrades and version sync are not performed.** Only missing apps are installed.
- **Split APKs** are installed with `install-multiple`; a split that depends on device-specific ABI or locale config may still be rejected by the target's package installer, in which case Firebreak records the failure and continues.
- **System apps** (preinstalled, not in `pm list packages -3`) are not copied as apps; a package can still be passed to `--data` if it has data directories.
- **Failure cleanup:** if a package fails mid-way, its archive and script are still removed from both devices by the deferred cleanup paths.
