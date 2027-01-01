#!/usr/bin/env bash
# Run on a fresh protected signing runner. No Gradle, Flutter or repository
# dependency code is invoked while the Android credential is available.
set -euo pipefail
umask 077
tools="$ANDROID_HOME/build-tools/36.0.0"
src=prepared/app-release.apk
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
printf '%s' "$ANDROID_STORE_B64" | base64 -d > "$work/signing.p12"
unset ANDROID_STORE_B64
[[ "$ANDROID_CERT_SHA256" =~ ^[a-f0-9]{64}$ ]]
[[ "$BUILD" =~ ^[0-9]+$ && "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
app_id=$(sed -n 's/^ *applicationId = "\([^"]*\)"/\1/p' app/android/app/build.gradle.kts)
[[ "$app_id" =~ ^[A-Za-z][A-Za-z0-9_.]+$ ]]
mkdir dist

sign_apk() {
    local input="$1" output="$2"
    "$tools/zipalign" -P 16 -f 4 "$input" "$work/aligned.apk"
    "$tools/apksigner" sign --ks "$work/signing.p12" --ks-key-alias "$ANDROID_KEY_ALIAS" \
        --ks-pass env:ANDROID_STORE_PASSWORD --key-pass env:ANDROID_KEY_PASSWORD \
        --v4-signing-enabled false --out "$output" "$work/aligned.apk"
    "$tools/zipalign" -P 16 -c 4 "$output"
    "$tools/apksigner" verify --print-certs "$output" > "$work/certs"
    grep -Fxi "Signer #1 certificate SHA-256 digest: $ANDROID_CERT_SHA256" "$work/certs" >/dev/null
    "$tools/aapt2" dump badging "$output" > "$work/badging"
    grep -F "package: name='$app_id' versionCode='$BUILD' versionName='$VERSION'" "$work/badging" >/dev/null
}

sign_apk "$src" dist/app.apk
"$tools/aapt2" dump resources dist/app.apk > "$work/resources"
for icon in lifeos_monochrome audio_service_{stop,pause,play_arrow,skip_previous,skip_next,fast_forward,fast_rewind}; do
    grep -Eq "drawable/$icon([[:space:]]|$)" "$work/resources"
done
abis=(arm64-v8a armeabi-v7a x86_64)
unzip -Z1 "$src" > "$work/entries"
unzip -p "$src" assets/flutter_assets/assets/legal/third-party-notices.txt | cmp - deployment/ci/legal/third-party-notices.txt
for abi in "${abis[@]}"; do
    grep -Fx "lib/$abi/libflutter.so" "$work/entries" >/dev/null
    grep -Fx "lib/$abi/libapp.so" "$work/entries" >/dev/null
    drop=()
    for other in "${abis[@]}"; do
        if [[ "$other" != "$abi" ]]; then drop+=("lib/$other/*"); fi
    done
    cp "$src" "$work/variant.apk"
    zip -qd "$work/variant.apk" "${drop[@]}"
    sign_apk "$work/variant.apk" "dist/$abi.apk"
    grep -Fx "native-code: '$abi'" "$work/badging" >/dev/null
done
