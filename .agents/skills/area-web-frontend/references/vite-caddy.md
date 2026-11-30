# Vite, Caddy, and Docker Compose

## Development

- Identify the package manager, workspace, and exact scripts from the manifests and lockfile. The architecture plans pnpm workspaces. When the package and script exist, use a command such as `pnpm --filter <web-package-name> run dev` from the root.
- If Vite runs in a container, verify the bind address and published port. Broaden the bind address only when development requires it. For HMR behind a proxy, check the existing configuration, port, and WebSocket forwarding first.
- Align the client base URL and Vite proxy with the production path. The Vite process must reach the proxy target. Services on the Compose network can use its internal DNS, while browsers need a resolvable address, often a same-origin path such as `/api`.
- Check the public prefix and the path Go and Chi expect before changing proxy rewrites. Verify a successful request and the response for an unknown API route. Preserve host and CORS restrictions while diagnosing routing.

## Production

- Follow the repository's web configuration. The architecture plans a static Vite build and an `area-web` image served by Caddy through Compose. Run the package build and check `build.outDir` if overridden, otherwise use `dist/`. Serve those files with the production configuration. Use `vite dev` for development and `vite preview` to preview a local build.
- Route API paths and other explicit endpoints before the SPA fallback to `index.html`. Check the bare `/api` path if exposed. Preserve or strip the prefix as the API contract requires. Verify JavaScript and CSS content types and the error response for missing assets.
- When serving under a subpath, align Vite's `base`, the router base, and the Caddy path. For a root deployment, follow existing settings.
- Treat exposed `VITE_*` variables as public. Vite replaces client-side values at build time. Changes to Compose variables after a build leave static files as built. Use relative paths where the architecture allows and follow the existing public configuration mechanism.

## Verify the served application

1. Build the web package with its actual script. For hosting or Dockerfile changes, build and start the service using the repository's Compose configuration if available.
2. Open the home page and load and reload a nested SPA route directly on the served origin. Check assets, content types, and console errors.
3. Request an existing API route and an unknown route or known error case. Verify status and response type. An HTML response containing the SPA shell on the API prefix indicates a routing error.
4. If only a local preview is available, report build validation separately from Caddy integration. Record the command and flow actually tested.

- [Vite static deployment](https://vite.dev/guide/static-deploy.html)
- [Vite environment variables and modes](https://vite.dev/guide/env-and-mode)
- [Caddy SPA routing](https://caddyserver.com/docs/caddyfile/patterns#single-page-apps-spas)
