# OpenAPI and Browser Sessions

## Client and contract

- Inspect the OpenAPI operations and the client on the working branch. The architecture plans `packages/api-client/` with `openapi-typescript` and `openapi-fetch`, and `packages/i18n/` with i18next. Check package names, scripts, and imports in the manifests.
- Reuse typed operations, error models, and the repository's generation procedure. Handle optional or nullable fields, pagination, and statuses according to the contract. Keep transport models and UI drafts separate when they have different shapes.
- Identify any missing route or operation and the specific requirement. When a requested test or demo needs mock responses, isolate them and state where they were used.
- Limit mutations to what the user requested. Follow the project's refresh strategy. After failure, keep the draft and provide actionable feedback. For asynchronous runs, show the server-reported status and refresh as the API allows. A `202` response indicates acceptance.

## Sessions and connections

- Follow the sign-in, sign-out, and expiry flows wired to the API. The architecture describes opaque server-side sessions and OAuth/OIDC flows. Determine session transport, callbacks, and redirect rules from the current contract and code, taking prototypes into account separately.
- Distinguish missing or expired sessions, access denials, and network failures. Prevent redirect loops and constrain return destinations to paths the app allows.
- Keep authorisation and business rules on the server. Use route guards to guide navigation. Follow the client's session conventions and keep OAuth secrets out of the browser, public configuration, application URLs, logs, and shared fixtures. Avoid persisting session tokens in `localStorage` or `sessionStorage`.
- For provider connections, use the API flow and return states. Show connection status from the server. Verify success, cancellation, and errors, and check that the user returns to the appropriate page.

## Targeted checks

Test the operation's documented statuses and their effect on the view. For edits, verify acceptance, actionable rejection, duplicate submission prevention, and input preservation on failure. For private screens, verify direct access with and without a session and expiry during an action.
