# syntax=docker/dockerfile:1
# Reproducible Android build: Node + JDK + Android SDK, then
# `expo prebuild` and `./gradlew assembleRelease`. Build context: repository root.
#
#   docker build -f mobile/android.Dockerfile --target apk --output type=local,dest=dist .
#
# Development build (expo-dev-client, debug key, for the OIDC redirect test):
#   docker build -f mobile/android.Dockerfile --target apk-dev --output type=local,dest=dist .
#
# Server address baked into the app (optional; the app default otherwise):
#   --build-arg EXPO_PUBLIC_API_URL=https://area.example.com/api
#
# Release signing (optional; without it the APK is signed with the debug key):
#   --build-arg SIGNING_ID=<SHA-256 of the keystore>
#   --secret id=android_keystore,src=$HOME/area-upload.jks
#   --secret id=android_store_password,env=AREA_UPLOAD_STORE_PASSWORD
#   --secret id=android_key_alias,env=AREA_UPLOAD_KEY_ALIAS
#   --secret id=android_key_password,env=AREA_UPLOAD_KEY_PASSWORD
# BuildKit secrets are mounted for one RUN only: they never land in a layer.
# Secret contents are not part of the cache key, so SIGNING_ID must change
# with the keystore; otherwise an APK signed with another key could be reused.
#
# The output holds the APK and SIGNER.txt, the certificate that signed it.
#
# Gradle and ccache keep their downloads and results in BuildKit cache mounts,
# which stay on the machine: a second local build is faster on its own. CI
# starts on an empty machine, so it saves them with `--target saved-cache` and
# gives them back with `--build-context restored-cache=<folder>`.

FROM node:26-trixie-slim AS node

# Empty unless the build passes a folder under this name (see above).
FROM scratch AS restored-cache

FROM eclipse-temurin:25-jdk-noble AS sdk
ENV ANDROID_HOME=/opt/android-sdk
ENV PATH=${ANDROID_HOME}/cmdline-tools/latest/bin:${ANDROID_HOME}/platform-tools:${PATH}
RUN apt-get update \
 && apt-get install -y --no-install-recommends ccache curl unzip libatomic1 \
 && rm -rf /var/lib/apt/lists/*
# Command-line tools 23.0; checksum from https://dl.google.com/android/repository/repository2-3.xml
ARG CMDLINE_TOOLS=commandlinetools-linux-16111833_latest.zip
ARG CMDLINE_TOOLS_SHA1=e025545c62a8e64c7559119566a569fb1dec5f60
RUN curl -fsSL -o /tmp/tools.zip "https://dl.google.com/android/repository/${CMDLINE_TOOLS}" \
 && echo "${CMDLINE_TOOLS_SHA1}  /tmp/tools.zip" | sha1sum -c - \
 && mkdir -p "${ANDROID_HOME}/cmdline-tools" \
 && unzip -q /tmp/tools.zip -d "${ANDROID_HOME}/cmdline-tools" \
 && mv "${ANDROID_HOME}/cmdline-tools/cmdline-tools" "${ANDROID_HOME}/cmdline-tools/latest" \
 && rm /tmp/tools.zip
# Versions from react-native/gradle/libs.versions.toml (Expo SDK 58). Update them
# with the SDK; Gradle downloads anything missing, so a stale value only costs time.
ARG ANDROID_PLATFORM=37
ARG ANDROID_BUILD_TOOLS=37.0.0
ARG ANDROID_NDK=27.1.12297006
ENV ANDROID_BUILD_TOOLS_VERSION=${ANDROID_BUILD_TOOLS}
RUN yes | sdkmanager --licenses > /dev/null \
 && sdkmanager --install "platform-tools" "platforms;android-${ANDROID_PLATFORM}" \
      "build-tools;${ANDROID_BUILD_TOOLS}" "ndk;${ANDROID_NDK}" > /dev/null

FROM sdk AS prebuild
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm
WORKDIR /src
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN npm install --global "$(node -p "require('./package.json').packageManager")"
COPY packages/api-client/package.json packages/api-client/
COPY packages/i18n/package.json packages/i18n/
COPY web/package.json web/
COPY mobile/package.json mobile/
RUN --mount=type=cache,id=pnpm-store,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --ignore-scripts --filter "@area/mobile..."
COPY packages/api-client packages/api-client
COPY packages/i18n packages/i18n
COPY mobile mobile

WORKDIR /src/mobile
ARG APP_VERSION=0.0.0
ARG APP_VERSION_CODE=1
ENV CI=1 APP_VERSION=${APP_VERSION} APP_VERSION_CODE=${APP_VERSION_CODE}
RUN pnpm run prebuild:android
# The OIDC and OAuth2 redirects come back through the `area://` scheme
# declared in app.json: fail here rather than ship an APK that cannot be reached.
RUN grep -q 'android:scheme="area"' android/app/src/main/AndroidManifest.xml \
 || { echo 'The area:// scheme is missing from AndroidManifest.xml (app.json "scheme")' >&2; exit 1; }

# React Native uses ccache as soon as it is installed; the Expo modules need the
# launcher. The last two settings let ccache reuse their precompiled headers.
ENV CMAKE_C_COMPILER_LAUNCHER=ccache CMAKE_CXX_COMPILER_LAUNCHER=ccache \
    CCACHE_COMPILERCHECK=content CCACHE_PCH_EXTSUM=true CCACHE_SLOPPINESS=pch_defines,time_macros

# Release APK: JavaScript bundled in, release keystore when provided.
FROM prebuild AS build
# The JavaScript bundle is produced by the Gradle step below, which reads
# EXPO_PUBLIC_API_URL; an empty value keeps the app's default address.
ARG EXPO_PUBLIC_API_URL=""
ARG SIGNING_ID=debug
RUN --mount=type=cache,id=gradle,target=/root/.gradle \
    --mount=type=cache,id=ccache,target=/root/.cache/ccache \
    --mount=type=bind,from=restored-cache,target=/restored-cache \
    --mount=type=secret,id=android_keystore,target=/run/secrets/upload.jks,required=false \
    --mount=type=secret,id=android_store_password,env=AREA_UPLOAD_STORE_PASSWORD,required=false \
    --mount=type=secret,id=android_key_alias,env=AREA_UPLOAD_KEY_ALIAS,required=false \
    --mount=type=secret,id=android_key_password,env=AREA_UPLOAD_KEY_PASSWORD,required=false \
    cp -a --update=none /restored-cache/. /root/ \
 && if [ -z "${EXPO_PUBLIC_API_URL}" ]; then unset EXPO_PUBLIC_API_URL; else echo "Server address: ${EXPO_PUBLIC_API_URL}"; fi \
 && if [ -s /run/secrets/upload.jks ]; then export AREA_UPLOAD_STORE_FILE=/run/secrets/upload.jks; \
      echo "Signing with the release keystore (${SIGNING_ID})"; else echo "No keystore: signing with the debug key"; fi \
 && cd android && ./gradlew --no-daemon --console=plain assembleRelease \
 && mkdir -p /out \
 && cp app/build/outputs/apk/release/app-release.apk "/out/area-${APP_VERSION}.apk" \
 && "${ANDROID_HOME}/build-tools/${ANDROID_BUILD_TOOLS_VERSION}/apksigner" verify --print-certs \
      "/out/area-${APP_VERSION}.apk" | tee /out/SIGNER.txt

FROM scratch AS apk
COPY --from=build /out/ /

# Development build (expo-dev-client): debug variant, signed with the debug
# key, JavaScript loaded from Metro, plain HTTP allowed. Used to test the
# native OIDC redirect (area://) against a local server.
FROM prebuild AS build-dev
RUN --mount=type=cache,id=gradle,target=/root/.gradle \
    --mount=type=cache,id=ccache,target=/root/.cache/ccache \
    --mount=type=bind,from=restored-cache,target=/restored-cache \
    cp -a --update=none /restored-cache/. /root/ \
 && cd android && ./gradlew --no-daemon --console=plain assembleDebug \
 && mkdir -p /out \
 && cp app/build/outputs/apk/debug/app-debug.apk "/out/area-${APP_VERSION}-dev.apk" \
 && "${ANDROID_HOME}/build-tools/${ANDROID_BUILD_TOOLS_VERSION}/apksigner" verify --print-certs \
      "/out/area-${APP_VERSION}-dev.apk" | tee /out/SIGNER.txt

FROM scratch AS apk-dev
COPY --from=build-dev /out/ /

# The content of the cache mounts after a build, for the next CI run. CACHE_ID
# must change at each run: BuildKit does not see what a cache mount holds.
FROM sdk AS save-cache
ARG CACHE_ID
RUN --mount=type=cache,id=gradle,target=/root/.gradle \
    --mount=type=cache,id=ccache,target=/root/.cache/ccache \
    echo "Saving the build cache of ${CACHE_ID}" \
 && mkdir -p /saved/.cache \
 && cp -a /root/.gradle /saved/.gradle \
 && cp -a /root/.cache/ccache /saved/.cache/ccache \
 && rm -rf /saved/.gradle/daemon /saved/.gradle/.tmp /saved/.gradle/jdks/*.tar.gz

FROM scratch AS saved-cache
COPY --from=save-cache /saved/ /
