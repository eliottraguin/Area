import type { ConfigContext, ExpoConfig } from 'expo/config'

// The release pipeline sets APP_VERSION (the git tag without its "v") and
// APP_VERSION_CODE (a monotonically increasing integer), so the installed
// APK reports the release it belongs to.
export default ({ config }: ConfigContext): ExpoConfig => ({
  ...(config as ExpoConfig),
  version: process.env.APP_VERSION ?? config.version,
  android: {
    ...config.android,
    versionCode: Number(process.env.APP_VERSION_CODE ?? 1),
  },
})
