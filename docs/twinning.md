# Twinning Sticks

`firebreak twin -s <source> -d <target>` makes the target's third-party apps, and optionally their data, match the source. It's what took my second Fire TV Stick from "roughly copied by hand" to the same home screen, icon order, wallpaper, widgets and Continue Watching list as the first.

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

Nothing changes without `--yes`. Read the dry run; it's short.

## Apps

For every third-party app on the source that is not present on the target (and not listed in `--exclude`):

1. `pm path <pkg>` on the source — collects the base APK and any splits.
2. Pulls them to a temp directory with `adb pull`.
3. `adb -s <target> install -r <apk>` (or `install-multiple -r` for splits).
4. Reads `versionName` back from the target and compares it with the source's.

APKs always come off the source Stick, never from the internet, so "same as the other Stick" is literally true. Anything in `--exclude` is skipped completely — a work app you don't want on the TV, say.

Version drift is normal. Mine ended up with SmartTube 32.99 on one Stick and 32.80 on the other, plus different Netflix, Disney+ and ITV builds. Firebreak reports it and leaves it alone; it never downgrades (`INSTALL_FAILED_VERSION_DOWNGRADE` is refused on these devices even with `-d`).

## App data (`--data`)

Data migration needs **live temporary root on both Sticks**:

```sh
firebreak root -s 192.168.1.50:5555 --ghostlock-dir <built GhostLock dir>   # source
firebreak root -s 192.168.1.51:5555 --ghostlock-dir <built GhostLock dir>   # target
firebreak twin -s 192.168.1.50:5555 -d 192.168.1.51:5555 \
  --data com.nuvio.tv,com.techgenius.tvoslauncher --yes --reboot
```

> Run the two `root` commands one after the other and don't hang about — root drops on reboot and GhostLock is flaky. Close whatever app you're migrating first.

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

UIDs differ per device. On my pair Nuvio was uid 10219 on the source and 10060 on the target; tvOS Launcher was 10124 and 10214. Untarring the archive as-is would leave the files owned by the wrong app (or nobody) with the wrong SELinux labels. So Firebreak extracts, chowns to the target's own uid, chmods 700, and runs `restorecon`. All of which is why it needs root at both ends.

### What a restore brought across

- **Nuvio:** the same Home as the source — *Continue Watching* progress, Popular rows, addon/source manifests, profiles, Trakt/Simkl and other auth preferences, stream link cache, watched items. The installed addon set lives in `files/datastore/plugin_settings.preferences_pb`; `shared_prefs/addon_manifest_cache.xml` alone listed ~23 addon hosts on the reference Stick.
- **tvOS Launcher:** `shared_prefs/home.xml` holds the exact icon `order`, wallpaper and widget configuration; `weather.xml` held the chosen city. Packages in the saved order that aren't installed (a removed BBC iPlayer, for example) are skipped by the launcher.

The launcher's `files/adb_rsa.*` key pair is copied too if present. It is harmless (device-local ADB keys), but you can exclude it by restricting what you copy if you prefer.

### After restore

Reboot the target (or pass `--reboot`). After boot, the Fire OS "We cannot detect your remote" dialog may briefly cover the screen — press OK on the remote (`input keyevent KEYCODE_DPAD_CENTER`) before checking the home screen. Open the migrated app and confirm it shows the expected data; run `firebreak verify -s <target>` to confirm the target still passes every check.

## Limitations

- `--data` needs root live on both Sticks; if either side isn't uid 0, the command says so and stops.
- Only missing apps are installed. Versions are never synced or downgraded.
- Split APKs go on with `install-multiple`. A split tied to a different ABI or locale can still be rejected by the target's installer; Firebreak notes the failure and carries on with the rest.
- System apps (anything not in `pm list packages -3`) aren't copied as apps. You can still pass one to `--data` if it has data directories.
- If a package fails halfway through, its tar and script are still cleaned up on both devices.
