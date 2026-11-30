# syntax=docker/dockerfile:1
# Reproducible Android build: Node + JDK + Android SDK, then
# `expo prebuild` and `./gradlew assembleRelease`. Build context: repository root.
#
#   docker build -f mobile/android.Dockerfile --target apk --output type=local,dest=dist .
#
# Release signing (optional; without it the APK is signed with the debug key):
#   --secret id=android_keystore,src=upload.jks
#   --secret id=android_store_password,env=AREA_UPLOAD_STORE_PASSWORD
#   --secret id=android_key_alias,env=AREA_UPLOAD_KEY_ALIAS
#   --secret id=android_key_password,env=AREA_UPLOAD_KEY_PASSWORD
# BuildKit secrets are mounted for one RUN only: they never land in a layer.

FROM node:26-trixie-slim AS node

FROM eclipse-temurin:17-jdk-noble AS sdk
ENV ANDROID_HOME=/opt/android-sdk
ENV PATH=${ANDROID_HOME}/cmdline-tools/latest/bin:${ANDROID_HOME}/platform-tools:${PATH}
RUN apt-get update \
 && apt-get install -y --no-install-recommends curl unzip libatomic1 \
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
RUN yes | sdkmanager --licenses > /dev/null \
 && sdkmanager --install "platform-tools" "platforms;android-${ANDROID_PLATFORM}" \
      "build-tools;${ANDROID_BUILD_TOOLS}" "ndk;${ANDROID_NDK}" > /dev/null

FROM sdk AS build
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm
WORKDIR /src
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN npm install --global "$(node -p "require('./package.json').packageManager")"
COPY packages/api-client/package.json packages/api-client/
COPY web/package.json web/
COPY mobile/package.json mobile/
RUN --mount=type=cache,id=pnpm-store,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --ignore-scripts --filter "@area/mobile..."
COPY packages/api-client packages/api-client
COPY mobile mobile

WORKDIR /src/mobile
ARG APP_VERSION=0.0.0
ARG APP_VERSION_CODE=1
ENV CI=1 APP_VERSION=${APP_VERSION} APP_VERSION_CODE=${APP_VERSION_CODE}
RUN pnpm run prebuild:android
RUN --mount=type=cache,id=gradle,target=/root/.gradle \
    --mount=type=secret,id=android_keystore,target=/run/secrets/upload.jks,required=false \
    --mount=type=secret,id=android_store_password,env=AREA_UPLOAD_STORE_PASSWORD,required=false \
    --mount=type=secret,id=android_key_alias,env=AREA_UPLOAD_KEY_ALIAS,required=false \
    --mount=type=secret,id=android_key_password,env=AREA_UPLOAD_KEY_PASSWORD,required=false \
    if [ -s /run/secrets/upload.jks ]; then export AREA_UPLOAD_STORE_FILE=/run/secrets/upload.jks; \
      echo "Signing with the release keystore"; else echo "No keystore: signing with the debug key"; fi \
 && cd android && ./gradlew --no-daemon --console=plain assembleRelease \
 && mkdir -p /out \
 && cp app/build/outputs/apk/release/app-release.apk "/out/area-${APP_VERSION}.apk"

FROM scratch AS apk
COPY --from=build /out/ /
