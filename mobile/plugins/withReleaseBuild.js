// Config plugin applied by `expo prebuild` (the android/ folder is generated,
// never committed). It makes the release build reproducible in CI:
//
// - Release signing reads the keystore from the environment, so no key ever
//   lands in the repository or an image. Without AREA_UPLOAD_STORE_FILE the
//   APK is signed with the debug key (installable, for pull request builds).
// - Gradle memory and parallelism are capped so CI runners are not OOM-killed.
const { withAppBuildGradle, withGradleProperties } = require('expo/config-plugins')

const RELEASE_SIGNING = `
        release {
            if (System.getenv("AREA_UPLOAD_STORE_FILE")) {
                storeFile file(System.getenv("AREA_UPLOAD_STORE_FILE"))
                storePassword System.getenv("AREA_UPLOAD_STORE_PASSWORD")
                keyAlias System.getenv("AREA_UPLOAD_KEY_ALIAS")
                keyPassword System.getenv("AREA_UPLOAD_KEY_PASSWORD")
            }
        }`

function withReleaseSigning(config) {
  return withAppBuildGradle(config, (cfg) => {
    let gradle = cfg.modResults.contents
    if (gradle.includes('AREA_UPLOAD_STORE_FILE')) return cfg

    const signingConfigs = /signingConfigs\s*\{/
    const releaseUsesDebug = /(release\s*\{[^}]*?)signingConfig\s+signingConfigs\.debug/s
    if (!signingConfigs.test(gradle) || !releaseUsesDebug.test(gradle)) {
      throw new Error('withReleaseBuild: android/app/build.gradle layout changed, update the plugin')
    }
    gradle = gradle.replace(signingConfigs, (m) => m + RELEASE_SIGNING)
    gradle = gradle.replace(
      releaseUsesDebug,
      '$1signingConfig System.getenv("AREA_UPLOAD_STORE_FILE") ? signingConfigs.release : signingConfigs.debug',
    )
    cfg.modResults.contents = gradle
    return cfg
  })
}

const GRADLE_PROPERTIES = {
  // Reuses the results of earlier builds, kept in ~/.gradle (see android.Dockerfile).
  'org.gradle.caching': 'true',
  'org.gradle.jvmargs': '-Xmx4g -XX:MaxMetaspaceSize=1g -Dfile.encoding=UTF-8',
  'org.gradle.parallel': 'false',
  'org.gradle.workers.max': '2',
  // Phones (arm64) and emulators (x86_64); skipping the 32-bit ABIs halves the build.
  reactNativeArchitectures: 'arm64-v8a,x86_64',
}

function withCiGradleProperties(config) {
  return withGradleProperties(config, (cfg) => {
    for (const [key, value] of Object.entries(GRADLE_PROPERTIES)) {
      const existing = cfg.modResults.find((item) => item.type === 'property' && item.key === key)
      if (existing) existing.value = value
      else cfg.modResults.push({ type: 'property', key, value })
    }
    return cfg
  })
}

module.exports = (config) => withCiGradleProperties(withReleaseSigning(config))
