# AREA Frontend Technology Selection

**Decision.** Use React, TypeScript and Vite for the web client and React Native with Expo for Android. Maintain two interfaces and share the typed HTTP client and translations. Users build workflows on the web. On Android, they list workflows, enable or disable them, and view their runs. The first Android MVP flow covers sign-in and workflow monitoring after the web and backend flow is integrated.

## Criteria and alternatives

The main criteria are WCAG AA accessibility, session security, staffing two clients with a team of four, sharing the OpenAPI contract, and building a reproducible APK. The scores below are weighted judgments from the exploratory report. The web scores reflect the earlier canvas prototypes. The chosen design uses a step list.

| Web option | Historical score | Findings |
| --- | ---: | --- |
| React + Vite | 88/100 | The tested canvas elements were keyboard-accessible. React concepts carry over to Android. |
| Svelte + Vite | 85/100 | Keyboard behavior was comparable in the prototype. The Android client would use a different UI model. |
| Vue + Vite | 83/100 | The tested controls and canvas worked. The measured bundle was smaller than React's in this experiment. |
| Angular | 75/100 | The HTML controls and test sign-in worked. Tab navigation could not reach nodes in the tested canvas library. |

| Android option | Historical score | Findings |
| --- | ---: | --- |
| React Native + Expo | 73/85 | Reuses TypeScript and the OpenAPI client. Switches appeared in the Android accessibility tree. The OIDC flow stopped before the code exchange completed in Expo Go. |
| Kotlin + Jetpack Compose | 63/85 | Provides native Android and Keystore access. Requires a second language and generated API client. Assessed from documentation. |
| Flutter | 62/85 | Provides a cross-platform SDK and its own APK build process. Requires Dart and a second generated API client. Assessed from documentation. |
| Lynx | 41/85 | The prototype displayed and updated workflows. TalkBack could not reach the rows or their switches in LynxExplorer. |

## Security, accessibility and delivery

- The API owns authorization and business validation. The clients use the same OpenAPI description. The shared package `packages/api-client/` is planned around `openapi-typescript` and `openapi-fetch`. The monorepo uses pnpm workspaces and plans shared i18next catalogues for English and French.
- The web prototype kept access tokens out of `localStorage` and `sessionStorage`. Verify session handling and OIDC redirects against the production API design. On Android, evaluate SecureStore for sensitive session data, test the native redirect and isolate session state by server address and account.
- The web builder represents one trigger, a sequence of reactions and at most one condition with two terminal branches. A step list reduces the work needed for keyboard interaction and screen-reader announcements. Test focus, reflow at 320 px and zoom at 200% on the web, and TalkBack on Android. The accessibility audit covers both clients, the tools and screens tested, and any remaining issues.
- Caddy serves the Vite output and proxies `/api`. Use an Expo development build to test OIDC with the native redirect scheme. The Node/JDK/Android SDK container builds the standalone APK with `expo prebuild --platform android` and Gradle. Verify installation and sign-in against a configurable server address.

## Prototype results and remaining validation

The exploratory report records a common screen with a workflow list, last run status, an enable/disable switch and English/French localisation against a mock API. In Chromium, the four web prototypes passed the axe-core checks on the tested screens and completed the mock OIDC flow with PKCE. The Android test showed three labelled switches for Expo on the emulator. The mock provider returned control to Expo Go, which restarted before the code exchange could finish. The prototype source files were not committed, so the report documents the results and protocol without a complete reproducible fixture. [Frontend comparison and protocol, commit 83de972](https://github.com/eliottraguin/Area/blob/83de972cceca192fba2e28e6eb909d9fbd2ca996/docs/technical_choices/frontend-choice.md)

Validate the chosen design by building, saving and reopening a workflow with the keyboard against the shared API contract. Install the Android APK and record the build variant, server address, sign-in and monitoring checks, and TalkBack results. [Delivery milestones and acceptance criteria](additional-requirements.md)
