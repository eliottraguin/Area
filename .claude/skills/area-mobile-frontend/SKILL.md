---
name: area-mobile-frontend
description: "Build, fix, troubleshoot, and review AREA's Android client in React Native, TypeScript, and Expo. Use for screens and native navigation, workflow monitoring and run status, enable and disable actions, configurable server addresses, OpenAPI, mobile sessions, tests, TalkBack accessibility, French and English translations, and APK builds or installation with Expo and Gradle."
---

# AREA Mobile Frontend

## Start with the shipped client

1. Read the repository instructions and milestone scope. Consult the [architecture decision](https://github.com/eliottraguin/Area/blob/main/docs/technical_choices/architecture-choice.md), relevant ADRs, and the OpenAPI contract of the Go and Chi API. Follow the team's latest decisions on scope and tooling.
2. Locate the Android package, manifest, lockfile, Expo configuration, navigation, HTTP client, translations, tests, and CI. The monorepo plans a mobile/ app and shared API client and translations. Check actual paths and versions before adding a dependency.
3. Work on the Android frontend. Consult the API and shared packages when integrating screens. The web client builds workflows. Android monitors and manages them. For the agreed MVP, connect Android after validating the web and backend flow, with a configurable server address, local sign-in, a list, and the latest status. Follow the team's milestones for detailed history, enable and disable actions, and OIDC.

## Build, troubleshoot, or review

- **Build or fix.** Start with a user flow and a real or mocked API response, depending on the task. Reuse components, styles, navigation, and TypeScript conventions. Handle loading, empty, error, access denied, success, and retry states. Verify the active entry point and the app's state after it returns from the background.
- **Troubleshoot.** Trace the action through React state, request, response, cache, and render. For Android issues, distinguish navigation, the effective URL, native configuration, connectivity, and the installed build. Confirm the cause with an observation or test.
- **Review.** List findings by severity with file and line, preconditions, user impact, and a focused fix. Distinguish confirmed defects, conditional risks, and style preferences. Check affected flows and the APK. Edit the code when the request includes a fix.

## Preserve guarantees

- Distinguish UI state from server-confirmed state. Prevent duplicate submissions, handle late responses, and retain useful data after failures.
- Bind sessions, requests, and caches to the active server and account. Keep tokens out of the bundle, URLs, logs, and UI messages.
- Verify native interactions, accessible labels, and French and English strings. Test on Android and record the exact build type, device, and server.

## Load relevant references

- [React Native screens and navigation](references/ecrans-react-native.md) for user flows, monitoring, controls, and UI states.
- [OpenAPI, networking, and Android sessions](references/api-reseau-session.md) for the server address, typed client, authentication, and cache consistency.
- [Expo, Gradle, and APKs](references/expo-gradle-apk.md) for native configuration, debugging, and installable builds.
- [Accessibility, translations, and review](references/accessibilite-tests-revue.md) for TalkBack, French and English, test selection, and technical review.

## Verify the result

Run the relevant mobile package scripts and test the changed flow. For changes to networking, navigation, native configuration, or the build, prefer testing an installed APK. Report the result, commands, environment, and any remaining checks.
