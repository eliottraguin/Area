# Expo, Gradle, and Android APKs

## Follow the project build pipeline

- Check the package manager, Expo SDK, compatible Node, JDK, and Android SDK versions, Gradle Wrapper, expected build variant, and CI scripts. Use the client configuration and lockfile. Determine whether android/ is versioned or generated before changing native configuration.
- Prefer existing Expo settings and config plugins when the project generates android/. If prebuild is needed, follow the project's procedure and inspect generated files. Preserve legitimate native changes during regeneration.
- Distinguish Expo Go, development builds, and standalone APKs. Changes to native dependencies, permissions, or redirect schemes may require a new build. To reproduce a release, run AREA's Gradle, Compose, or CI script and verify the delivered APK and its variant.
- Keep the keystore, passwords, and secrets out of the repository and bundle. Use the CI signing mechanism. Record relevant JDK and SDK versions, signing tool, commands, and artifact path.

## Validate the installed artifact

1. Follow the procedure from a clean checkout. For Android delivery changes, verify the expected files and an installable APK are produced.
2. Install the APK on a compatible emulator or device, for example with adb install. Open it, enter the actual test server address, and exercise the changed flow. For standalone APKs, confirm the app starts without Metro.
3. Diagnose failures by stage, including dependency resolution, compilation, signing, installation, startup, and networking. Read Gradle errors or Android logs while protecting sensitive data.
4. Report when validation covers only a JavaScript test, export, or development build. Identify checks still needed on the release artifact.

- [Expo local Android setup](https://docs.expo.dev/get-started/set-up-your-environment/)
- [Expo installable APKs](https://docs.expo.dev/build-reference/apk/)
- [Android adb](https://developer.android.com/tools/adb)
