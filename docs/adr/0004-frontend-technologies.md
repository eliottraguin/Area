# ADR-0004: Use React with Vite for the web client and React Native with Expo for Android

- **Status:** Accepted
- **Accepted on:** 2026-12-14
- **Date:** 2026-12-01
- **Deciders:** AREA team (four people)

## Why this record

Two clients share one generated API client and one set of translations. Replacing either framework later means rewriting that client and possibly giving up the shared packages.

## Context

The brief asks for a web client that builds workflows and an Android client that lists, switches and monitors them. Both talk to the same server through one OpenAPI description, and both must meet the accessibility, localization and reproducible delivery requirements. See the AREA brief, sections “Clients & Server” and “Deliverables and expectations”.

This choice follows the backend decisions and does not reopen them. The server is written in Go ([ADR-0001](0001-backend-language.md)) on PostgreSQL ([ADR-0002](0002-persistence-engine.md)). It is a modular monolith started in two roles, `api` and `worker`, in one repository ([architecture choice](../technical_choices/architecture-choice.md)). The clients only see the `api` role. Everyone on the team already knew TypeScript, and nobody is recorded as knowing Dart or Kotlin.

What the architecture imposes on the clients:

| Decision in the architecture choice | Consequence for the clients |
|---|---|
| One OpenAPI description served by `api`, checked by a contract test | Both clients are built against the same contract. A client that can use a generated client without a second language costs less to keep in sync. |
| Monorepo with `packages/api-client` (`openapi-typescript`, `openapi-fetch`) and `packages/i18n` (i18next catalogs) | The web and Android apps share the client and the translations only if both run TypeScript. |
| Opaque sessions in PostgreSQL, single-use OAuth `state`, PKCE, exact redirect allow list | Each client needs an OIDC library with PKCE and a safe place for the session token. The mobile client needs a fixed native redirect scheme. |
| Step-list builder, not a node canvas | The web framework does not need a graph editor. Keyboard access and WCAG AA come from ordinary HTML. |
| Expo development builds, APK built by our own pipeline (`expo prebuild`, `./gradlew assembleRelease`), not by EAS | The Android framework must build an APK from the command line in a container and allow a custom redirect scheme. |
| `area-web` image served as static files by Caddy, `/api` proxied to `api` | The web client builds to a static folder, without server-side rendering. Full-stack frameworks are discouraged by the brief. |

## Decision drivers

| # | Criterion | Weight | Why |
|---|---|---|---|
| C1 | Session security | 3 | the brief treats it as a requirement, and the clients hold the session |
| C2 | Accessibility | 3 | WCAG AA on the web, TalkBack on Android |
| C3 | Shared contract and packages | 3 | one generated client and one set of translations for two clients |
| C4 | Team familiarity | 2 | four people, one week for the Plan milestone |
| C5 | Reproducible delivery | 2 | static web image, APK built in a container |
| C6 | Maintenance and ecosystem | 2 | contributors and releases from the GitHub snapshot of 2026-11-25 |
| C7 | Localization | 1 | the catalogs are plain data and every candidate has a library |

## Options considered

The web client lists, edits and builds workflows: React, Vue, Svelte and Angular. The Android client lists workflows, shows their status and switches them on or off: React Native with Expo, Flutter, Kotlin with Jetpack Compose and Lynx. React Native Web and Flutter Web are not kept for the web client, because the architecture choice keeps a separate React app, since accessibility needs more manual work through `react-native-web`.

Scores go from 0 to 5 and come from the documentation of each tool, the maintenance snapshot and the architecture choice. The detail of each score and its source is in the [frontend choice](../technical_choices/frontend-choice.md#appendix-detailed-scoring).

### Web client

| Criterion | Weight | React | Vue | Svelte | Angular |
|---|---|---|---|---|---|
| C4 Familiarity | 2 | 3 | 3 | 3 | 3 |
| C3 Shared contract | 3 | 5 | 4 | 4 | 4 |
| C1 Session security | 3 | 4 | 4 | 4 | 4 |
| C2 Accessibility | 3 | 5 | 4 | 4 | 4 |
| C7 Localization | 1 | 5 | 4 | 3 | 3 |
| C5 Delivery | 2 | 4 | 4 | 4 | 4 |
| C6 Maintenance | 2 | 5 | 4 | 4 | 5 |
| **Total (/80)** | | **71** | **62** | **61** | **63** |

### Android client

| Criterion | Weight | React Native (Expo) | Flutter | Kotlin (Compose) | Lynx |
|---|---|---|---|---|---|
| C4 Familiarity | 2 | 3 | 1 | 1 | 3 |
| C3 Shared contract | 3 | 5 | 2 | 2 | 4 |
| C1 Session security | 3 | 4 | 4 | 4 | 1 |
| C2 Accessibility | 3 | 4 | 4 | 5 | 2 |
| C7 Localization | 1 | 4 | 4 | 5 | 3 |
| C5 Delivery | 2 | 4 | 4 | 4 | 2 |
| C6 Maintenance | 2 | 5 | 5 | 5 | 2 |
| **Total (/80)** | | **67** | **54** | **58** | **38** |

### Option A: React + Vite (web) and React Native + Expo (Android)

- Pros: one TypeScript codebase language for both clients, so `packages/api-client` and `packages/i18n` are used as they are. React has the largest set of accessible primitives (React Aria, Radix). Expo provides `expo-secure-store` (Android Keystore) and `expo-auth-session` (PKCE), and works with the development builds that the architecture already requires. Vite builds a static folder for Caddy, and `expo prebuild` plus Gradle builds the APK in a container.
- Cons: two UI codebases to maintain, since screens and components are not shared. Gradle needs a lot of memory.

### Option B: Svelte, Vue or Angular (web)

- Pros: any of them works with the same generated client, because the contract does not depend on the framework. Svelte warns about accessibility problems at compile time. Angular has a strong ecosystem.
- Cons: no shared programming model with the Android client. Svelte has no official i18n solution. Angular ships a compile-time i18n that does not read the shared i18next catalogs.

### Option C: Kotlin with Jetpack Compose (Android)

- Pros: the most direct accessibility semantics, Android Keystore and AppAuth used directly.
- Cons: a second language that nobody knows, and a second generated client to keep in sync with the TypeScript one. It only comes out ahead if Kotlin gets familiarity 3 and a generated client counts as shared (68 against 67).

### Option D: Flutter (Android)

- Pros: a cross-platform SDK, `flutter_secure_storage` and `flutter_appauth`, an APK built from the command line.
- Cons: Dart, which nobody knows, and a second generated client.

### Option E: Lynx (Android)

- Pros: one codebase for several platforms, TypeScript.
- Cons: no secure token storage found in its documentation, an accessibility trait that only accepts image, button and text so a switch with a checked state cannot be expressed, a native host app to build and maintain, and about 110 contributors with less than two years of history.

### Security and dependencies

Most of the session security lives on the server and is already decided: opaque sessions in PostgreSQL, single-use `state`, PKCE and an exact redirect allow list. The clients have three open points:

- where the web client keeps its session token and how it sends it to `api`; it must not leave a long-lived token in the browser storage;
- the OIDC library of each client, how it is maintained, and how it validates `state` and the redirect parameters;
- the Android login, which Expo Go cannot complete with a custom redirect scheme, so the flow is developed on development builds from week 1.

[OAuth 2.0 for Native Apps](https://www.rfc-editor.org/rfc/rfc8252.html) · [OAuth 2.0 security recommendations](https://www.rfc-editor.org/rfc/rfc9700.html)

## Decision

We choose **React with Vite and TypeScript** for the web client (71/80) and **React Native with Expo** for the Android client (67/80). Both live in the monorepo next to `server/`, with `packages/api-client` and `packages/i18n` shared between them.

The shared programming model is what separates the options: it lets the generated OpenAPI client, the types, the translations and the workflow logic be written once (C3, C4, C7). React also has the most accessible primitives for a step-list builder (C2), and Expo covers secure storage and PKCE with the development builds we already plan (C1). Svelte, Vue and Angular would work with the same contract, but they give up this shared model. Kotlin and Flutter need a second language and a second client. Lynx lacks what the session and the accessibility criteria require.

## Consequences

- **Positive:** one contract client and one set of catalogs for both clients, changed in a single pull request; a static web image served by Caddy; an APK built in our own container without EAS.
- **Negative / accepted trade-offs:** two UI codebases to maintain; the Kotlin gap is small (67 against 58 by default, and the order changes in one scenario), accepted because a second client would still have to be kept in sync with the first; Expo may not cover a platform feature, in which case Kotlin is revisited.
- **Follow-up actions:**
  - Decide where the web client keeps its session token, as part of the identity and sessions decision.
  - Choose the OIDC library for each client.
  - Run the Android login on a development build with the native redirect scheme.
  - Produce the accessibility audit for both clients (keyboard, 320 px reflow and 200% zoom on the web, TalkBack on Android).

## References

- AREA brief, sections “Clients & Server” and “Deliverables and expectations”
- [Frontend choice](../technical_choices/frontend-choice.md) (scores, sources, maintenance snapshot)
- [Architecture choice](../technical_choices/architecture-choice.md) · [Additional requirements](../technical_choices/additional-requirements.md)
- [ADR-0001: backend language](0001-backend-language.md) · [ADR-0002: persistence engine](0002-persistence-engine.md)
- [openapi-typescript](https://openapi-ts.dev/) · [React Aria](https://react-spectrum.adobe.com/react-aria/) · [expo-secure-store](https://docs.expo.dev/versions/latest/sdk/securestore/) · [expo-auth-session](https://docs.expo.dev/versions/latest/sdk/auth-session/) · [React Native accessibility](https://reactnative.dev/docs/accessibility) · [Lynx accessibility guide](https://lynxjs.org/next/guide/inclusion/accessibility.md)
