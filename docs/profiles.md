# Profiles

A profile is a JSON file describing one device build and how it should look after Firebreak. The embedded profile is [`internal/profile/profiles/mantis-ns6711.json`](../internal/profile/profiles/mantis-ns6711.json); `firebreak profile show` prints it, and `firebreak profile show --profile-file path.json` (or any command with `--profile-file`) uses a custom one.

Profiles are compiled into the binary with `go:embed`, so adding one means dropping a JSON file into `internal/profile/profiles/` and rebuilding. For experiments, `--profile-file` loads any path without rebuilding.

## Schema

```jsonc
{
  "id": "mantis-ns6711",
  "name": "Fire TV Stick 4K (1st gen) · Fire OS 6.7.1.1 / NS6711.5908",
  "description": "…",
  "match": {
    "model": "AFTMM",
    "device": "mantis",
    "build_prefix": "NS6711",
    "api": "25",
    "fingerprint_contains": "Amazon/mantis/mantis"
  },
  "expect": {
    "amazon_enabled_max": 62,
    "note": "…"
  },
  "home_activity": "com.techgenius.tvoslauncher/.MainActivity",
  "settings_activity": "com.kj.fstvsettings/.SettingsHubActivity",
  "settings": [
    { "namespace": "secure", "key": "limit_ad_tracking", "value": "1" }
  ],
  "remove": ["com.amazon.venezia", "…"],
  "protected": ["com.amazon.venezia", "…"],
  "core_keep": ["com.amazon.vizzini", "…"],
  "keep_hint": "…",
  "disable_components": [
    { "component": "com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler", "note": "…" }
  ],
  "extra_user_disables": [
    { "user": 10, "package": "com.amazon.hybridadidservice" }
  ],
  "core_apps": [
    { "package": "com.kj.fstvsettings", "name": "Firebreak TV Settings hub", "version": "bundled", "bundled": true, "required": true },
    { "package": "org.beebplayer.android.debug", "name": "Beeb", "version": "v0.1.6-firetv.1", "url": "https://…/Beeb-FireTV-0.1.6-preview.apk", "required": true }
  ],
  "suggested_apps": [
    { "package": "com.nuvio.tv", "name": "Nuvio", "note": "…" }
  ],
  "notes": ["…"]
}
```

Unknown JSON fields are rejected (`DisallowUnknownFields`), so typos fail loudly instead of being ignored.

### Field reference

| Field | Meaning |
|---|---|
| `id`, `name` | Required identifiers. `id` is the embedded file stem. |
| `match.model`, `match.device` | Exact `ro.product.model` / `ro.product.device`. |
| `match.build_prefix` | Must prefix `ro.build.display.id` or `ro.build.version.incremental`. On the reference build, display is `NS6711` and the user-facing build number in the fingerprint is `5908N`. |
| `match.api` | Exact `ro.build.version.sdk`. |
| `match.fingerprint_contains` | Substring of `ro.build.fingerprint`. |
| `expect.amazon_enabled_max` | Verify fails if more `com.amazon.*` packages are enabled. Must be > 0. |
| `home_activity`, `settings_activity` | Component names verified via `resolve-activity` (optional, but omit only if you don't want the check). |
| `settings[]` | `namespace` must be `secure`, `global` or `system`; values cannot contain newlines. |
| `remove[]` | Amazon packages to uninstall for user 0. Must be non-empty, valid package names, no duplicates. |
| `protected[]` | Subset of `remove` that needs temporary root. Everything else is attempted as the ADB shell user. |
| `core_keep[]` | Packages that must never be removed. **Validation fails if `remove` intersects this list.** |
| `disable_components[]` | Components to disable under root (`package/.Class` or `package/full.Class`). |
| `extra_user_disables[]` | Packages to `pm disable-user --user <n>` under root. |
| `core_apps[]` | `required` apps missing from the device are reported by `plan`/`verify` and installed by `apps`. `bundled: true` is only valid for the hub. Other apps need an `https://` URL; only direct `.apk` links are auto-downloaded. |
| `suggested_apps[]` | Shown as optional; installed with `apps --optional` or `--only <pkg>`. |
| `notes[]` | Printed in `profile show`. |

## Validation rules

`profile.Load` (called for every command) rejects a profile when:

- `id` or `name` is missing, `remove` is empty, or `expect.amazon_enabled_max` ≤ 0;
- a package name doesn't match `^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`;
- `remove` contains duplicates;
- `protected` contains a package not in `remove`;
- `remove` contains anything from `core_keep` (**the safety rail**);
- a setting has an unknown namespace, an empty/newline key, or a newline value;
- a component isn't `package/.Class` or `package/full.Class`;
- an app URL isn't `http(s)`;
- `home_activity` or `settings_activity` isn't a valid component.

## Writing a profile for another build

1. Connect to the target and snapshot it: `firebreak scan -s <serial> -o stock.json`.
2. Copy `mantis-ns6711.json` to a new file and update `id`, `name`, `match` (model/device/build prefix/API/fingerprint from the snapshot), and `expect`.
3. Start from the package lists **of your build**: compare the snapshot's `amazon_enabled` against `remove`, and keep the `core_keep` list aligned with what you want to preserve (Alexa, account, remote, keyboard, settings, WebView).
4. Move packages that refuse to uninstall as shell (they return `Cannot disable a protected package`-style failures under `pm uninstall`) into `protected`.
5. Validate with a dry run: `firebreak plan -s <serial> --profile-file my-build.json`. Only once the plan looks right run `apply --yes --profile-file my-build.json`.
6. Optionally rebuild so `firebreak profile list` includes it.

Profiles are intentionally strict and small: if a field isn't listed above, it isn't supported. That is what keeps `apply` predictable.

## Why `core_keep` exists

During the manual process, a removal list typed from memory would have taken out packages the user wanted (`com.amazon.dcp` was the live example: it ended up removed on one Stick and kept on the other, with no functional difference observed). Encoding "never remove" next to "remove" turns that class of mistake into a startup error rather than a surprise after a reboot.

The reference `core_keep` set (30 packages):

- **Alexa / Vizzini**: `com.amazon.vizzini`, `com.amazon.vizzini.ftvcds`, `com.amazon.alexa.datastore.app`
- **Account / identity**: `com.amazon.imp`, `com.amazon.dcp`, `com.amazon.dcp.contracts.library`, `com.amazon.dcp.contracts.framework.library`, `com.amazon.identity.auth.device.authorization`, `com.amazon.mvpdauth`, `com.amazon.dpcclient`
- **Remote / keyboard / Bluetooth**: `com.amazon.fireinputdevices`, `com.amazon.autopairservice`, `com.amazon.tv.ime`, `com.amazon.device.smartkeymanager`, `com.amazon.device.blepa`, `com.amazon.device.bluetoothdfu`, `com.amazon.device.bluetoothkeymaplib`, `com.amazon.device.bluetoothpa`, `com.amazon.whasettings`
- **Settings**: `com.amazon.tv.settings.v2`, `com.amazon.tv.settings.core`, `com.amazon.device.settings`, `com.amazon.device.settings.sdk.internal.library`
- **WebView / framework**: `com.amazon.webview`, `com.amazon.webview.chromium`, `com.amazon.tv.intentsupport`, `com.amazon.providers`, `com.amazon.providers.tv`, `com.amazon.providers.contentsupport`, `com.amazon.firetv.youtube`
