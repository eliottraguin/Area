# Android guide

How the installable APK is built, signed, installed and checked. To run the
app during development, see the [development guide](development.md#6-run-the-mobile-client).

- [How the APK is built](#how-the-apk-is-built)
- [Build the APK locally](#build-the-apk-locally)
- [Get an APK from CI or a release](#get-an-apk-from-ci-or-a-release)
- [Install it](#install-it)
- [Check it](#check-it)
- [Release signing](#release-signing)
- [Known limitation: test APKs and plain HTTP](#known-limitation-test-apks-and-plain-http)

## How the APK is built

The APK never comes from a cloud service (EAS). It is built by
[`mobile/android.Dockerfile`](../../mobile/android.Dockerfile), the same way
on a laptop and in CI:

1. An image with JDK 17, Node.js and the Android SDK (command-line tools,
   platform, build-tools and NDK, checksum-verified).
2. `pnpm install` of the mobile app and the shared API client.
3. `expo prebuild` generates the native `android/` project (never committed).
   The config plugin [`mobile/plugins/withReleaseBuild.js`](../../mobile/plugins/withReleaseBuild.js)
   adds release signing from the environment and caps Gradle's memory.
4. `./gradlew assembleRelease` produces the APK, for `arm64-v8a` (phones) and
   `x86_64` (emulators).

| Build argument | Default | Becomes |
| --- | --- | --- |
| `APP_VERSION` | `0.0.0` | `versionName`, shown to users |
| `APP_VERSION_CODE` | `1` | `versionCode`, must increase with every release |
| `EXPO_PUBLIC_API_URL` | empty: the app default `http://10.0.2.2:8080` | the server address baked into the app; use an HTTPS URL |
| `SIGNING_ID` | `debug` | a non-secret name of the signing key; see below |

The output folder holds the APK and `SIGNER.txt`, the certificate that signed
it (printed by `apksigner verify --print-certs`, which also fails the build if
the signature is invalid).

Releases derive both from the tag: `v1.2.3` gives `1.2.3` and
`1 × 1,000,000 + 2 × 1,000 + 3 = 1002003`.

## Build the APK locally

Needs Docker and about 10 GB of free disk space. The first build downloads
the Android SDK and Gradle dependencies (around 10 minutes); later builds
reuse Docker's cache.

```sh
docker build -f mobile/android.Dockerfile --target apk \
  --output type=local,dest=dist \
  --build-arg APP_VERSION=0.1.0 --build-arg APP_VERSION_CODE=1000 \
  --build-arg EXPO_PUBLIC_API_URL=https://area.example.com/api .
ls dist/          # area-0.1.0.apk  SIGNER.txt
```

Without a keystore, the APK is signed with the Android debug key: it installs
and runs, but it is not a release build. To sign with the release keystore:

```sh
export AREA_UPLOAD_STORE_PASSWORD=… AREA_UPLOAD_KEY_ALIAS=area-upload AREA_UPLOAD_KEY_PASSWORD=…
docker build -f mobile/android.Dockerfile --target apk --output type=local,dest=dist \
  --secret id=android_keystore,src="$HOME/area-upload.jks" \
  --secret id=android_store_password,env=AREA_UPLOAD_STORE_PASSWORD \
  --secret id=android_key_alias,env=AREA_UPLOAD_KEY_ALIAS \
  --secret id=android_key_password,env=AREA_UPLOAD_KEY_PASSWORD \
  --build-arg SIGNING_ID="release-$(sha256sum "$HOME/area-upload.jks" | cut -c1-16)" \
  --build-arg APP_VERSION=0.1.0 --build-arg APP_VERSION_CODE=1000 .
grep "certificate DN" dist/SIGNER.txt     # your certificate, not CN=Android Debug
```

BuildKit secrets are mounted for the Gradle step only and never stored in an
image layer. Their content is **not** part of Docker's cache key, which is why
`SIGNING_ID` exists: without a value that changes with the keystore, Docker
could reuse an APK signed earlier with another key. CI derives it from the
keystore's hash. Reclaim the disk space afterwards with `docker buildx prune`
if needed.

## Get an APK from CI or a release

| Source | Where | Signed with |
| --- | --- | --- |
| Pull request or `main` (when `mobile/` changed) | Actions run, then **Artifacts**, then `area-apk-<commit sha>` | debug key |
| Release `vX.Y.Z` | the GitHub release's assets: `area-X.Y.Z.apk`, `SHA256SUMS` and `SIGNER.txt` | release keystore, always: a release fails without it |

The server address baked into CI and release APKs comes from the repository
variable `AREA_PUBLIC_API_URL` (Settings, then Secrets and variables, then
Actions, then Variables), e.g. `https://area.example.com/api`. Unset, the app
keeps its emulator default.

## Install it

**Emulator (x86_64).** Create a device in Android Studio's Device Manager
with an x86_64 system image (API 35 or 36) and start it, then:

```sh
adb install -r dist/area-0.1.0.apk
adb shell monkey -p com.area.mobile 1        # launch the app
```

**Phone (arm64).** Either enable *Developer options*, then *USB debugging*,
and run the same `adb install` command, or copy the file to the phone and
open it, allowing your file manager to install unknown apps.

An APK signed with another key cannot be installed over an existing one:
uninstall first (`adb uninstall com.area.mobile`).

## Check it

| What | Command | Expected |
| --- | --- | --- |
| It starts | open **AREA** | the "AREA" title and a status line |
| Version | `adb shell dumpsys package com.area.mobile \| grep version` | `versionCode` and `versionName` from the build arguments |
| Signature | `apksigner verify --print-certs area-0.1.0.apk` | `CN=Android Debug` without a keystore, the release certificate otherwise |
| Integrity (CI, releases) | `sha256sum --check SHA256SUMS` | `OK` |
| JavaScript errors | `adb logcat \| grep ReactNativeJS` | no errors |

`adb` and `apksigner` come with the Android SDK (`platform-tools/` and
`build-tools/<version>/`), installed by Android Studio.

## Release signing

Release APKs are signed with an upload keystore kept outside the repository.

### Create the keystore (once per project)

```sh
export AREA_KS_PASS="$(openssl rand -base64 24)"
keytool -genkeypair -v -storetype PKCS12 \
  -keystore ~/area-upload.jks -alias area-upload \
  -keyalg RSA -keysize 4096 -validity 10000 \
  -dname "CN=AREA, O=Epitech, C=FR" \
  -storepass:env AREA_KS_PASS -keypass:env AREA_KS_PASS
keytool -list -v -keystore ~/area-upload.jks -storepass:env AREA_KS_PASS | grep SHA256:
```

- PKCS12 keystores use one password for the store and the key.
- Keep the file and the password in an encrypted KeePassXC database
  (`area-secrets.kdbx`, the `.jks` as an attachment), stored in two places,
  with its master password shared in person with a second member. GitHub
  secrets cannot be read back: they are not a backup. A lost keystore means
  later APKs cannot be installed over earlier ones.
- Share the certificate's SHA-256 fingerprint with the team: it is public and
  lets anyone check a release APK with `apksigner verify --print-certs`.
- Never commit the keystore and never send it or its password in clear text.

### Give it to CI

Repository secrets (only the repository owner can create them on a personal
repository):

```sh
R=eliottraguin/Area
base64 -w0 ~/area-upload.jks | gh secret set ANDROID_KEYSTORE_BASE64 --repo $R
gh secret set ANDROID_STORE_PASSWORD --repo $R      # prompts for the value
gh secret set ANDROID_KEY_PASSWORD   --repo $R      # same password
gh secret set ANDROID_KEY_ALIAS      --repo $R --body area-upload
```

Only the release workflow passes them to the build, and it fails before
publishing anything when one is missing. Pull request and `main` builds stay
signed with the debug key, so a pull request can never sign with the release
key. The release notes and `SIGNER.txt` show the certificate that signed the
APK.

## Known limitation: test APKs and plain HTTP

A release APK targets Android 16, which refuses plain `http://` traffic. Built
without `EXPO_PUBLIC_API_URL`, the app points to `http://10.0.2.2:8080`
(reachable only from an emulator, and plain HTTP), so it shows "The server
cannot be reached." against a local server: the app starts and the error path
works, but no version is shown. Built with an HTTPS address
(`EXPO_PUBLIC_API_URL`, or `AREA_PUBLIC_API_URL` in CI), it reaches that
server from any device.

To see the full flow today, use a development build, which allows plain HTTP:

```sh
cd server && go run ./cmd/area api          # terminal 1
pnpm --filter @area/mobile android          # terminal 2, emulator running
```

The server address setting in the app (a subject requirement) will replace
the build-time address.
