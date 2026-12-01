# Choosing the Frontend Technologies for the AREA Clients

We are a team of four. The brief asks for a web client that builds workflows and an Android client that monitors and manages them. Both talk to the same server through its OpenAPI contract, and both have to meet the accessibility, localization, and reproducible delivery requirements. See the AREA brief, sections “Clients & Server” and “Deliverables and expectations”, and the scope in #3.

This choice follows the backend decisions and does not reopen them. The server is written in Go ([backend choice](backend-choice.md)) on PostgreSQL ([persistence choice](persistence_choice.md)), and it is a modular monolith started in two roles, `api` and `worker`, with one repository for everything ([architecture choice](architecture-choice.md), A2). The clients only see the `api` role, through one OpenAPI description. Everyone on the team already knew TypeScript, and nobody is recorded as knowing Dart or Kotlin.

## What the Architecture Imposes on the Clients

The architecture choice fixes several things that the client frameworks must fit. Each row is a criterion of the scoring below.

| Decision in the architecture choice | Consequence for the clients | Criterion |
| --- | --- | --- |
| One OpenAPI description served by `api`, one contract test (§6.3, §7.7) | Both clients are built against the same contract. A client that can use a generated client without a second language costs less to keep in sync. | Shared contract and packages |
| Monorepo with `packages/api-client` (`openapi-typescript`, `openapi-fetch`) and `packages/i18n` (i18next catalogs), pnpm workspaces (§7.5) | The web and Android apps can share the generated client and the translations only if they run JavaScript or TypeScript. | Shared contract and packages, Localization |
| Opaque sessions stored in PostgreSQL, single-use OAuth `state`, PKCE on the web and in Expo, exact redirect allow list (§6.3) | Each client needs an OIDC library with PKCE and a safe place for the session token. The mobile client needs a fixed native redirect scheme. | Session security |
| Step-list builder, not a node canvas (§7.6) | The web framework does not need a graph editor. The builder is a form with a vertical list of steps and two side-by-side branches, so keyboard access and WCAG AA come from ordinary HTML. | Accessibility |
| Expo development builds, and the APK built by our own pipeline with `expo prebuild` and `./gradlew assembleRelease`, not by EAS (§7.6, SYS-RELEASE) | The Android framework must produce an APK from the command line inside a container, and must allow a custom redirect scheme for the login. | Reproducible delivery, Session security |
| `area-web` image served as static files by Caddy, `/api` proxied to `api` (§7.8) | The web client must build to a static folder. No server-side rendering. | Reproducible delivery |
| Full-stack frameworks are strongly discouraged by the brief (§1.1) | Next.js and similar frameworks are out. The clients stay separate codebases with an HTTP boundary. | Candidates |
| Configurable server address in the mobile client (§7.6) | The generated client takes its base URL at runtime. | Shared contract and packages |

## Candidates

The web client lists, edits, and builds workflows, so we looked at the four main web frameworks: React, Vue, Svelte, and Angular. The Android client lists workflows, shows their status, and lets users switch them on or off, so we looked at React Native with Expo, Flutter, Kotlin with Jetpack Compose, and Lynx. We did not keep React Native Web or Flutter Web for the web client, because the architecture choice already compares Expo for the web (`react-native-web`) with a separate React app and keeps the separate app, since accessibility needs more manual work through `react-native-web`.

## Maintenance Snapshot

We looked at the repositories on GitHub on 2026-11-25. All of them received commits that same week.

| Web | React | Vue | Svelte | Angular |
| --- | --- | --- | --- | --- |
| First commit | 2013 | 2018 | 2016 | 2014 |
| Stars | about 253,000 | about 55,000 | about 90,000 | about 102,000 |
| Contributors | about 2,000 | about 670 | about 1,000 | about 2,700 |
| Latest release | v19.3.1 (2026-10-14) | v3.5.46 (2026-11-20) | 5.59.1 (2026-11-20) | v22.3.0 (2026-11-18) |

| Android | React Native | Expo | Flutter | Kotlin (Jetpack Compose) | Lynx |
| --- | --- | --- | --- | --- | --- |
| First commit | 2015 | 2016 | 2015 | not on GitHub | March 2025 |
| Stars | about 127,000 | about 54,000 | about 181,000 | not on GitHub | about 15,000 |
| Contributors | about 4,400 | about 2,300 | about 2,500 | not on GitHub | about 110 |

Jetpack Compose is developed by Google inside the Android Open Source Project, so it has no repository we can compare with the others. Every candidate is actively maintained, and the large frameworks are backed by a company (Meta, Google) or a very large community. Lynx is the exception. It has roughly 20 to 40 times fewer contributors than React Native and Expo and less than two years of history, so we expect to find fewer answers when something breaks.

To reproduce the snapshot, read the stars and the creation date of each repository (`facebook/react`, `vuejs/core`, `sveltejs/svelte`, `angular/angular`, `facebook/react-native`, `expo/expo`, `flutter/flutter`, `lynx-family/lynx`), the latest release, and the contributors page. The numbers change every day, so the date above matters.

```sh
gh api repos/facebook/react --jq '[.created_at, .stargazers_count] | @tsv'
gh api repos/facebook/react/releases/latest --jq '[.tag_name, .published_at] | @tsv'
```

## Scoring

We scored each candidate from 0 to 5 on the criteria above, plus maintenance. The scores are our judgment from the documentation of each tool, from the maintenance snapshot, and from the decisions of the architecture choice. Each “Why” cell names the source it relies on, so anyone can check a score against it.

Session security, accessibility, and the shared contract weigh 3, because the brief treats the first two as requirements and the architecture makes the third one the reason to share code between the two clients. Familiarity, delivery, and maintenance weigh 2. Localization weighs 1, because the catalogs are plain data and every candidate has a library for them.

### Web client

| Criterion | Weight | React | Vue | Svelte | Angular | Why |
| --- | --- | --- | --- | --- | --- | --- |
| Team familiarity | 2 | 3 | 3 | 3 | 3 | We know TypeScript. We did not record who has used any of the four, so they score the same until the team tells us otherwise. |
| Shared contract and packages | 3 | 5 | 4 | 4 | 4 | `openapi-typescript` and `openapi-fetch` work with any framework, and `packages/api-client` can be used by all four. React scores 5 because the web and Android apps then share the same programming model and the same i18next bindings, so more code moves between them. |
| Session security | 3 | 4 | 4 | 4 | 4 | PKCE is done by an OIDC library such as `oidc-client-ts` in all four, and the session rules live on the server (opaque sessions, single-use `state`, redirect allow list). Where the web client keeps its session token is still open, see Security and Dependencies. |
| Accessibility | 3 | 5 | 4 | 4 | 4 | The builder is a list of steps, so WCAG AA depends on ordinary HTML and on the component libraries. React has the largest set of accessible primitives (React Aria, Radix). Svelte warns about accessibility problems at compile time. Vue and Angular (CDK) have fewer or less used equivalents. |
| Localization | 1 | 5 | 4 | 3 | 3 | `packages/i18n` holds i18next catalogs. `react-i18next` and `vue-i18n` read them directly. Svelte has no official solution. Angular ships its own compile-time i18n, which does not read the shared catalogs. |
| Reproducible delivery | 2 | 4 | 4 | 4 | 4 | All four build a static folder from the command line, which Caddy serves from the `area-web` image. |
| Maintenance and ecosystem | 2 | 5 | 4 | 4 | 5 | Contributors and release dates from the snapshot above. |
| **Weighted total (/80)** | | **71** | **62** | **61** | **63** | |

The 8 to 10 points of lead of React come from the shared contract (3 points), accessibility (3), localization (1 to 2), and, against Vue and Svelte, maintenance (2). If every framework scored 5 on the shared contract, React would still lead with 71 against 66 for Angular.

### Android client

| Criterion | Weight | React Native (Expo) | Flutter | Kotlin (Compose) | Lynx | Why |
| --- | --- | --- | --- | --- | --- | --- |
| Team familiarity | 2 | 3 | 1 | 1 | 3 | React Native and Lynx use TypeScript and React concepts. Flutter needs Dart and Kotlin is a new language with the Android SDK, and nobody is recorded as knowing either. |
| Shared contract and packages | 3 | 5 | 2 | 2 | 4 | React Native reuses `packages/api-client` and `packages/i18n` as they are. Lynx also runs TypeScript, but its components differ from React's. OpenAPI Generator has `dart-dio` and `kotlin` clients, but they would be a second client to keep in sync next to the TypeScript one. |
| Session security | 3 | 4 | 4 | 4 | 1 | Expo has `expo-secure-store` (Android Keystore) and `expo-auth-session` (PKCE), and the architecture already plans development builds for the custom redirect scheme. Flutter has `flutter_secure_storage` and `flutter_appauth`. Kotlin uses the Android Keystore and AppAuth directly. We found nothing equivalent in the Lynx documentation. |
| Accessibility | 3 | 4 | 4 | 5 | 2 | React Native exposes roles and states to TalkBack. Flutter and Kotlin have their own accessibility APIs, and Compose semantics are the most direct. The Lynx accessibility guide documents a trait that only accepts image, button, and text, so a switch with a checked state cannot be expressed. |
| Localization | 1 | 4 | 4 | 5 | 3 | React Native reads the shared i18next catalogs and `expo-localization` gives the device language. Flutter has `intl`, and Kotlin uses the string resources of Android. Lynx documents `i18next`, and we found no device language API. |
| Reproducible delivery | 2 | 4 | 4 | 4 | 2 | The architecture builds the APK in a CI container with `expo prebuild` and `./gradlew assembleRelease`. Flutter and Kotlin also build with Gradle from the command line. A Lynx app needs a native host app that we would have to build and maintain. |
| Maintenance and ecosystem | 2 | 5 | 5 | 5 | 2 | Contributors and activity from the snapshot above. |
| **Weighted total (/80)** | | **67** | **54** | **58** | **38** | |

React Native stays first, but the lead over Kotlin is smaller than over the others. It comes from familiarity and from the shared packages. If the team knew Kotlin (familiarity 3), Kotlin would reach 62. If a generated Kotlin client also counted as shared (4), it would reach 68 against 67, which is the one case where the order changes. We accept that risk, because the second client would still have to be kept in sync with the first.

## Why React and React Native Fit AREA

- **One generated client, one set of translations.** The server publishes one OpenAPI description. Both clients are TypeScript, so `packages/api-client` and `packages/i18n` are written once and used by both. A change to the contract and to its two clients lands in one pull request, which the monorepo of the architecture choice makes possible. [openapi-typescript](https://openapi-ts.dev/)
- **A builder that matches the workflow shape.** The brief bounds a workflow to one trigger, a linear chain, and at most one condition with two branches that never merge. The architecture choice builds this as a list of steps, so the web client needs ordinary components and forms, and React's accessible primitives cover them. We do not need a graph editor library. If the canvas comes back as a later improvement, `@xyflow/react` is a React library, which would be one more reason to stay with React. [React Aria](https://react-spectrum.adobe.com/react-aria/)
- **Session handling on Android.** Expo provides `expo-secure-store`, which keeps the token in the Android Keystore, and `expo-auth-session`, which builds the PKCE request. Both work with the development builds that the architecture choice already requires from week 1. We found no equivalent in the Lynx documentation. [expo-secure-store](https://docs.expo.dev/versions/latest/sdk/securestore/) · [expo-auth-session](https://docs.expo.dev/versions/latest/sdk/auth-session/)
- **Accessibility on Android.** React Native exposes roles and states to the Android accessibility services, so a switch can be announced as a checkable switch with its label. Lynx documents `accessibility-element`, `accessibility-label`, and `accessibility-trait`, but the trait only accepts image, button, and text. [React Native accessibility](https://reactnative.dev/docs/accessibility) · [Lynx accessibility guide](https://lynxjs.org/next/guide/inclusion/accessibility.md)
- **Reproducible delivery.** Vite produces a static folder for the `area-web` image served by Caddy. Expo can produce the Android project with `expo prebuild` and build it with Gradle in a container, as SYS-RELEASE requires, without EAS. Gradle needs a lot of memory, so the architecture choice limits its parallelism. [Expo prebuild](https://docs.expo.dev/workflow/prebuild/)

## Security and Dependencies

Most of the session security lives on the server and is already decided in the architecture choice: opaque sessions stored in PostgreSQL, single-use OAuth `state`, PKCE, and an exact redirect allow list. The clients have three open points.

- **Web session token.** Where the web client keeps it, and how it sends it to `api`, is part of ADR 0005 (identity and sessions). The decision must not leave a long-lived token in the browser storage.
- **OIDC library.** We still have to choose the library for each client, check how it is maintained, and validate the `state` and redirect parameters on both.
- **Android login.** Expo Go cannot complete the login with our custom redirect scheme, so the flow is developed on development builds from week 1.

[OAuth 2.0 for Native Apps](https://www.rfc-editor.org/rfc/rfc8252.html) · [OAuth 2.0 security recommendations](https://www.rfc-editor.org/rfc/rfc9700.html)

## Decision

We chose React with Vite and TypeScript for the web client, which scored 71 out of 80, and React Native with Expo for the Android client, which scored 67 out of 80. Both live in the monorepo next to `server/`, with `packages/api-client` and `packages/i18n` shared between them.

- **Svelte, Vue, and Angular** scored 61, 62, and 63 against 71. Any of them would work with the same generated client, because the contract does not depend on the framework. The gap comes from the shared programming model with React Native, from the accessibility ecosystem, and from the shared i18next catalogs.
- **Kotlin and Flutter** scored 58 and 54. They would give us a very good Android client, but they need a second language that nobody on the team knows and a second generated client next to the TypeScript one. We would revisit Kotlin if the Android client needs a platform feature that Expo does not cover.
- **Lynx** scored 38. It builds both clients from one codebase, but we found no secure token storage for it, its accessibility trait cannot express a switch, it needs its own native host app, and it is the youngest project of the list.

We accept that we will maintain two UI codebases. We keep the cost down by sharing the generated OpenAPI client, the types, the translations, and the workflow logic between them. Screens and components are not shared.
