# FAQ

### Is this safe? Will I brick my Stick?

Firebreak only orchestrates `adb`, profile-based uninstalls of Amazon packages, settings changes, app installs and an upstream temporary-root exploit you build yourself. It never touches the preloader, bootloader, LK or TEE, never downgrades firmware, and never runs GhostLock's kamakiri/preloader scripts. Still: you are modifying system software on your own device. Warranty and Amazon ToS considerations are yours to judge. Read the plan before `--yes`, and keep `state.json`/`plan.txt` snapshots.

### Which devices are supported?

Today there is one embedded profile: `mantis-ns6711` for the Fire TV Stick 4K (1st gen), model `AFTMM`, codename `mantis`, Fire OS 6.7.1.1 / build NS6711.5908, Android 7.1.2 / API 25. Other builds need a profile JSON based on a `firebreak scan` of the device — see [profiles.md](profiles.md). `apply` refuses to run on an unmatched device.

### Does Alexa still work? The remote? The keyboard? The account?

Those are exactly what `core_keep` protects: Vizzini (Alexa), IMP/DCP identity libraries, the remote/Bluetooth packages, `tv.ime` (keyboard), `tv.settings.v2`/`.core`, WebView and framework providers. The profile validator refuses to load if any of them appear in `remove`. The reference Sticks kept Alexa, remote, keyboard and account sign-in after 111 packages were removed.

### Why is `com.amazon.dcp` not removed?

Because on the two reference Sticks it was removed on one and kept on the other, with no observable difference in Alexa or account behaviour. Keeping it is the conservative reading of "keep account/DCP working". The DCP contract libraries, IMP and identity auth packages are in `core_keep` regardless.

### Why does iPlayer not work after de-Amazoning? What is Beeb?

The stock BBC iPlayer needs Amazon's App Store licensing service (`com.amazon.venezia`) and fails with *"Amazon Appstore connection failure"* once the store is removed. Restoring the App Store defeats the purpose. [Beeb](https://github.com/blaze237/beeb-android) is an open-source Fire TV fork of the BBC iPlayer app that doesn't need the App Store; it is a required app in the profile. On the reference Sticks, `uk.co.bbc.iplayer` was removed and Beeb installed. If you are outside the UK, remove Beeb from your profile copy.

### Why do I need root? What needs it?

51 of the 111 packages are "protected" and refuse `pm uninstall --user 0` as the ADB shell user. Disabling the stock Settings handler and the child-profile ad service (`pm disable`, `pm disable-user --user 10`) also needs root. Everything else — privacy settings, 60 uninstalls, installing apps, twinning apps — works without root.

### Is the root permanent? Is it safe to reboot?

No and yes. GhostLock gives a temporary root that lasts until the next reboot. After applying root-only changes, let Firebreak finish its 25-second flush wait, then reboot. Root is gone afterwards, and `verify` checks for that (it shows a warning while root is still live).

### GhostLock failed. What now?

It is flaky. Wait for the Stick to finish booting, make sure it is online in `adb devices`, and run `firebreak root` again. The root command retries the polling window and reports clearly whether uid 0 is live. Only ever use the upstream GhostLock repository you cloned yourself — Firebreak ships no binaries from it.

### Why the 25-second wait after package changes?

Fire OS's PackageManager writes `package-restrictions.xml` lazily (~10 s). Rebooting immediately after `pm uninstall --user 0` or `pm disable-user` can lose the change, and the package comes back after boot. Firebreak runs `sync` and waits 25 s (`--flush-wait`) before it reports success or reboots.

### Can I restore a removed package?

Yes. From a normal ADB shell:

```sh
adb -s <serial> shell cmd package install-existing --user 0 <package>
```

For a protected package, do it while temporary root is live:

```sh
adb -s <serial> shell su -c 'cmd package install-existing --user 0 <package>'
```

Re-enable the Settings handler with `su -c 'pm enable com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler'`. Each `apply --yes` snapshot's `plan.txt` lists the exact `install-existing` commands for what was planned. Uninstall the hub with `adb uninstall com.kj.fstvsettings`. A factory reset restores Fire OS completely.

### Does it work with multiple devices/phones connected?

Firebreak requires `-s <serial>` when more than one adb device is online, and the profile match is checked before any change. The `twin` command always requires both `-s` (source) and `-d` (target) and refuses identical serials.

### Why is the embedded `mantis-ns6711.json` not a script?

Package state changes between sessions and mistakes stick (HB Video Player installed where Nuvio was expected, the App Store coming back after an early reboot). Keeping the data in one validated JSON profile makes the plan reviewable, the diff explicit, and a new build a matter of data, not code.

### Why was `com.nx.video.player` removed in the reference twin?

Because it is **HB Video Player**, not Nuvio. Nuvio is `com.nuvio.tv`. It was kept by mistake during a manual pass and removed once the package list on the source Stick was compared. `twin` exists precisely so package names come from the source device, not from memory.

### What about SmartTube / Tailscale versions?

SmartTube's two reference Sticks run different versions (32.80 and 32.99). Fire OS refuses downgrades (`INSTALL_FAILED_VERSION_DOWNGRADE`, even with `-d`), so Firebreak reports drift and leaves apps alone. Tailscale's current releases need Android 8+ (API 26); the original Stick's 1.44.0 APK works on API 25. That is why Tailscale is a *suggested* app with a note rather than a required download — `firebreak twin` can copy the working APK from a source Stick.

### Does Firebreak replace Pi-hole or a firewall?

No. DNS/network-level blocking is out of scope. Firebreak handles what lives on the Stick: packages, settings, apps and app data.

### Does Firebreak phone home or collect anything?

No. It is a static Go binary with no telemetry, no analytics and no network code except downloading app APKs from the official URLs in the profile when you run `apps --yes`, and the optional check for updates you trigger by visiting GitHub. Snapshots (`state.json`, backup directories) are written locally and contain device details; keep them private.

### Can I use the Firebreak TV Settings hub separately?

Yes. The source is in [`apps/tv-settings-hub/`](../apps/tv-settings-hub/) and the APK is embedded in the binary; `firebreak apps --yes --only com.kj.fstvsettings` extracts and installs it. It is a tiny launcher activity that opens the standard Settings intent.
