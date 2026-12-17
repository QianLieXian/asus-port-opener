# Android build

The app targets Android 15 (API 35), compiles against API 36, and supports
Android 5.0 (API 21) and later. It uses native Android controls and JSch 0.2.26.

Install Java 21, zip/unzip, and prepare a directory with these inputs:

- `android-16/`: Android SDK Build Tools 36.0.0 from Google's
  `build-tools_r36_linux.zip` archive (the archive directory uses the Android
  version name).
- `android-36/android.jar`: Android SDK Platform 36.
- `ecj.jar`: Maven `org.eclipse.jdt:ecj:3.39.0`.
- `jsch.jar`: Maven `com.github.mwiede:jsch:0.2.26`.

Run `./build.sh` with `ANDROID_KIT` pointing at that directory,
`ANDROID_KEYSTORE` pointing at a private PKCS#12 or compatible signing store
with an alias named `asus-port-opener`, and `ANDROID_KEY_PASSWORD` set in the
environment. The build reads the checked-in `../router.sh` and verifies that
the APK contains the same bytes. It creates
`out/ASUS-Router-Port-Opener-Android.apk`. Never commit the signing key or password.

The Android app stores only public SSH host keys. SSH passwords, private keys
and key passphrases are not saved. A first connection requires fingerprint
approval; a changed host key is refused. If a key legitimately changes,
verify it separately before clearing the app's pin by clearing app data.
