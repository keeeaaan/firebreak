# TV Settings Hub (`com.kj.fstvsettings`)

A tiny (~12 KB) Android TV activity that catches the standard
`android.settings.SETTINGS` intent on Amazon Fire OS and offers a simple menu
of the Settings pages that Fire OS leaves accessible to unprivileged apps:

- My Fire TV / Device (`android.settings.DEVICE_INFO_SETTINGS`)
- Network & Wi-Fi (`android.settings.WIFI_SETTINGS`)
- Applications (`android.settings.APPLICATION_SETTINGS`)
- Controllers & Bluetooth (`com.amazon.tv.settings.v2/.tv.controllers_bluetooth_devices.ControllersAndBluetoothActivity`)

## Why

On Fire OS 6.7.1.1, `android.settings.SETTINGS` resolves to
`com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler`, which does nothing.
Third-party launchers (e.g. tvOS Launcher) that call the standard Settings intent
therefore appear to "do nothing".

After installing this hub, disable the dummy component as root so the intent
resolves straight to `com.kj.fstvsettings/.SettingsHubActivity`:

```sh
adb shell su -c 'pm disable com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler'
adb shell cmd package resolve-activity --brief -a android.settings.SETTINGS
# -> com.kj.fstvsettings/.SettingsHubActivity
```

Fire TV's main `PreferencesActivity` and pages such as Display & Sounds /
Accessibility / My Account are guarded by the signature permission
`com.amazon.tv.permission.LAUNCHER_SETTINGS`; a normal third-party app cannot
launch them.

## Build

Built with Android build-tools (`aapt2`, `d8`/R8, `zipalign`, `apksigner`) and
`android.jar` for API 25. No third-party dependencies.

```sh
# compile resources/manifest
aapt2 link -o base.apk --manifest AndroidManifest.xml -I $ANDROID_JAR --java gen

# compile + dex
javac -source 8 -target 8 -bootclasspath $ANDROID_JAR -classpath $ANDROID_JAR \
      -d classes src/com/kj/fstvsettings/SettingsHubActivity.java
jar cf app.jar -C classes .
java -cp r8.jar com.android.tools.r8.D8 --lib $ANDROID_JAR --min-api 21 --output . app.jar

# add classes.dex to base.apk, zipalign, sign
zip -j base.apk classes.dex
zipalign -f 4 base.apk aligned.apk
apksigner sign --ks debug.keystore --ks-pass pass:android --key-pass pass:android \
           --out tv-settings-hub.apk aligned.apk
```

Firebreak embeds the built APK at `internal/bundled/tv-settings-hub.apk` (via
`go:embed`) and installs it with `firebreak apps --yes --only com.kj.fstvsettings`.
If you rebuild the APK, copy it over `internal/bundled/tv-settings-hub.apk` so the
binary and this source stay in sync.
