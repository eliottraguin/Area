# Final: changes after the MVP

This guide records changes made after the MVP. For the MVP release and its
limitations at that time, see the [MVP guide](mvp.md).

## Sign-in and external identities

Google sign-in is available through the API. The web client still uses email
and password: a tab keeps its session across reloads, while a new tab requires
sign-in. Production Google sign-in screens are tracked separately in
[#122](https://github.com/eliottraguin/Area/issues/122) and
[#43](https://github.com/eliottraguin/Area/issues/43).

The API supports creating an account with a verified Google identity or
explicitly linking it to an existing AREA account. Google sign-in and connector
consent are separate. See the [OIDC guide](oidc.md) for configuration, client
flows, account conflicts and verification.

The API can run multiple OIDC providers at once. Each sign-in attempt stays
bound to its issuer and callback. See [Add a provider](oidc.md#add-a-provider)
for the folder layout, deployment settings and supported provider features.
