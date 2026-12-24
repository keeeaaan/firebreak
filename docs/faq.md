# FAQ

Short answers to the things people actually ask. If something here contradicts what the tool does, the tool is right and this page needs fixing.

### Is this safe? Will I brick my Stick?

No tool that removes system packages can promise that. What Firebreak does is keep the risky parts away from your Stick: it uses plain `adb` and a profile of package names, never touches the preloader, bootloader, LK or TEE, never downgrades firmware, and never runs GhostLock's kamakiri or preloader scripts. You're still changing system software on a device you own, so the warranty and Amazon's terms are your call. Read the plan before you type `--yes`, and keep the `state.json` / `plan.txt` snapshots it writes.

### Which devices are supported?

Today there is one embedded profile: `mantis-ns6711` for the Fire TV Stick 4K (1st gen), model `AFTMM`, codename `mantis`, Fire OS 6.7.1.1 / build NS6711.5908, Android 7.1.2 / API 25. Other builds need a profile JSON based on a `firebreak scan` of the device — see [profiles.md](profiles.md). `apply` refuses to run on an unmatched device.

### Does Alexa still work? The remote? The keyboard? The account?

That's what `core_keep` is for: Vizzini (Alexa), the IMP/DCP identity libraries, the remote and Bluetooth packages, `tv.ime` (keyboard), `tv.settings.v2`/`.core`, WebView and the framework providers. Put any of them in `remove` and the profile refuses to load. On both Sticks Alexa, the remote, the keyboard and account sign-in kept working after all 111 packages were gone.

### Why is `com.amazon.dcp` not removed?

Honestly? Because one Stick ended up with it removed and the other didn't, and afterwards I couldn't tell them apart. Alexa and sign-in worked either way. Leaving it installed is the option that can't break anything, so that's the one in the profile. The DCP contract libraries, IMP and identity auth packages stay in `core_keep` regardless.

### Why does iPlayer not work after de-Amazoning? What is Beeb?

The stock BBC iPlayer leans on Amazon's App Store licensing service (`com.amazon.venezia`) and dies with *"Amazon Appstore connection failure"* as soon as the store is gone. Putting the store back rather defeats the point. [Beeb](https://github.com/blaze237/beeb-android) is an open-source Fire TV fork of iPlayer that doesn't need it, so it's a required app in the profile. On my two Sticks `uk.co.bbc.iplayer` was removed and Beeb took its place. Outside the UK? Take Beeb out of your profile copy.

### Why do I need root? What needs it?

51 of the 111 packages are "protected": `pm uninstall --user 0` just refuses them as the ADB shell user. Disabling the stock Settings handler and the child-profile ad service needs root too. Everything else — privacy settings, the 60 ordinary uninstalls, installing apps, copying apps between Sticks — works over plain ADB.

### Is the root permanent? Is it safe to reboot?

No. GhostLock's root lasts until the next reboot, and rebooting is safe. Let Firebreak finish its 25-second wait after the root-only changes, then reboot. Root is gone when it comes back up; `verify` warns you while it's still live.

### GhostLock failed. What now?

It's flaky — that's GhostLock, not something Firebreak can fix. Let the Stick finish booting, check it shows up in `adb devices`, and run `firebreak root` again. Firebreak polls for uid 0 and tells you plainly whether it got there. Use only the upstream GhostLock repo you cloned and built yourself; Firebreak ships none of it.

### Why the 25-second wait after package changes?

Because Fire OS's PackageManager writes `package-restrictions.xml` about ten seconds late. Reboot straight after `pm uninstall --user 0` or `pm disable-user` and the change is lost — the package is back after boot. Firebreak runs `sync` and waits 25 s (`--flush-wait`) before it calls anything done or reboots.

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

Because `com.nx.video.player` is **HB Video Player**, not Nuvio. Nuvio is `com.nuvio.tv`. I'd written the wrong package down during a manual pass and only noticed when the two Sticks' package lists were compared side by side. That's the whole reason `twin` reads names off the source Stick instead of asking you to type them.

### What about SmartTube / Tailscale versions?

SmartTube's two reference Sticks run different versions (32.80 and 32.99). Fire OS refuses downgrades (`INSTALL_FAILED_VERSION_DOWNGRADE`, even with `-d`), so Firebreak reports the drift and leaves both alone. Tailscale is the awkward one: current releases need Android 8+ (API 26), while the 1.44.0 APK runs fine on API 25. That's why it's a *suggested* app with a note rather than a required download — `firebreak twin` can copy the working APK off a Stick that already has it.

### Does Firebreak replace Pi-hole or a firewall?

No. DNS/network-level blocking is out of scope. Firebreak handles what lives on the Stick: packages, settings, apps and app data.

### Does Firebreak phone home or collect anything?

No. It's a static Go binary: no telemetry, no analytics, no phone-home. The only network traffic is downloading app APKs from the official URLs in the profile when you run `apps --yes` (and going to GitHub yourself to check for a newer release). Snapshots and backups stay on your machine and contain device details, so don't publish them.

### Can I use the Firebreak TV Settings hub separately?

Yes. The source is in [`apps/tv-settings-hub/`](../apps/tv-settings-hub/) and the APK is embedded in the binary; `firebreak apps --yes --only com.kj.fstvsettings` extracts and installs it. It is a tiny launcher activity that opens the standard Settings intent.
