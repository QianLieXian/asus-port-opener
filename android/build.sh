#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
: "${ANDROID_KIT:?Set ANDROID_KIT to the directory containing android-36/android.jar, android-16/ build tools, ecj.jar and jsch.jar}"
: "${ANDROID_KEYSTORE:?Point to your PKCS12 signing key outside the source tree}"
: "${ANDROID_KEY_PASSWORD:?Set the keystore password}"
bt="$ANDROID_KIT/android-16"; sdk="$ANDROID_KIT/android-36/android.jar"
out="$PWD/out"; work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
mkdir -p "$out" "$work/classes" "$work/dex" "$work/assets"
cp ../router.sh "$work/assets/router.sh"
mkdir "$work/assets/licenses"
cp third-party/* "$work/assets/licenses/"
"$bt/aapt2" compile --dir res -o "$work/resources.zip"
"$bt/aapt2" link -I "$sdk" --manifest AndroidManifest.xml -A "$work/assets" -o "$work/base.apk" "$work/resources.zip"
java -jar "$ANDROID_KIT/ecj.jar" -source 1.8 -target 1.8 -warn:none -cp "$sdk:$ANDROID_KIT/jsch.jar" -d "$work/classes" $(find src -name '*.java')
(cd "$work/classes" && zip -qr "$work/app.jar" .)
# Android does not use Java multi-release classes. Drop these before D8.
cp "$ANDROID_KIT/jsch.jar" "$work/jsch.jar"
zip -dq "$work/jsch.jar" 'META-INF/versions/*' 'module-info.class' 2>/dev/null || true
"$bt/d8" --release --min-api 21 --lib "$sdk" --output "$work/dex" "$work/app.jar" "$work/jsch.jar"
(cd "$work/dex" && zip -q -j "$work/base.apk" ./*.dex)
"$bt/zipalign" -f -p 4 "$work/base.apk" "$work/aligned.apk"
"$bt/apksigner" sign --ks "$ANDROID_KEYSTORE" --ks-pass env:ANDROID_KEY_PASSWORD --ks-key-alias asus-port-opener --out "$out/ASUS-Router-Port-Opener-Android.apk" "$work/aligned.apk"
"$bt/apksigner" verify --verbose --print-certs "$out/ASUS-Router-Port-Opener-Android.apk"
unzip -p "$out/ASUS-Router-Port-Opener-Android.apk" assets/router.sh | cmp - ../router.sh
for notice in third-party/*; do unzip -p "$out/ASUS-Router-Port-Opener-Android.apk" "assets/licenses/$(basename "$notice")" | cmp - "$notice"; done
"$bt/aapt2" dump badging "$out/ASUS-Router-Port-Opener-Android.apk" | grep -E '^(package:|sdkVersion|targetSdkVersion|launchable-activity)'
sha256sum "$out/ASUS-Router-Port-Opener-Android.apk"
