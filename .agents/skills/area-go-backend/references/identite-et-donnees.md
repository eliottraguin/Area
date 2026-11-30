# Identity, Connections, Administration, and User Data

- Distinguish AREA identity, access to a resource, and the OAuth2 grant given to a connector. Follow the identity module for registration, confirmation, local sign-in, and OIDC. Use opaque sessions stored in PostgreSQL if the repository has implemented that decision. Test expiry, revocation, sign-out, and access across two test accounts.
- For OAuth2 or OIDC callbacks, verify the flow association, allowed redirects, and single-use state according to the agreed conventions. Use PKCE and validate identity tokens with the provider and selected library. Distinguish AREA session tokens from third-party tokens.
- Route reading, encryption, rotation, and revocation of third-party tokens through the connections module. Keep keys in secret configuration. Check concurrent refresh flows and their effects on queued work.
- For administrative actions, check the role on the server, apply the agreed revocation behaviour, and record the required audit entry. For exports, deletion, or purging, identify affected data, relationships, third-party effects, and backup impact. Document the retention policy.
- For template imports, validate format, structure, references, and subscriptions before confirming the write. Keep secrets out of exports and verify that failed imports leave no partial template.
