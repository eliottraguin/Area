# OpenAPI, Networking, and Android Sessions

## Configure and reach the API

- Identify the generated client, spec, and generation command in use. Reuse shared package types and operations when available. Follow documented methods, paths, statuses, error schemas, and responses without bodies. Keep mocks aligned with the contract and distinguish mock checks from real integration checks.
- Allow users to enter and change the API address. Normalise and validate the URL and any prefix. Follow the project transport policy and limit HTTP exceptions to authorised test configurations. Verify the resolved URL without exposing tokens or sensitive parameters.
- In the Android Studio emulator, 10.0.2.2 refers to the host loopback interface. On a physical device, use a reachable network address or the deployed HTTPS URL. Check the published port, network rules, and API path before attributing the problem to the client.
- Distinguish network failures, timeouts, HTTP errors, and unreadable responses. Map expected errors to localised messages. A gateway error or HTML response can indicate a wrong base URL or prefix.

## Isolate identity and data

- Scope sessions, caches, and requests to the normalised server address and account. When users switch servers or sign out, remove previous authorisation, clear or isolate private data, and cancel requests or ignore their results. Require a session for the new target before making protected calls.
- Follow the Go backend's session transport. Store necessary data using the project's secure storage, such as Expo SecureStore. Handle restoration, missing data, sign-out, and expiry. Prevent retry or navigation loops when several requests detect an expired session.
- Distinguish AREA sign-in from external service authorisation. For OIDC work, follow the redirect scheme and backend rules, including PKCE as required by the chosen flow. Test success, cancellation, and refusal in an appropriate Expo development build. Keep server secrets out of the app and public configuration.

- [Android emulator network addresses](https://developer.android.com/studio/run/emulator-networking-address)
- [Expo authentication](https://docs.expo.dev/guides/authentication/)
- [Expo SecureStore](https://docs.expo.dev/versions/latest/sdk/securestore/)
- [openapi-fetch](https://openapi-ts.dev/openapi-fetch/)
