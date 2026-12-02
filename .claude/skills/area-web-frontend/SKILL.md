---
name: area-web-frontend
description: "Build, fix, and review AREA's web client, a React, TypeScript, and Vite SPA. Use for pages, components, navigation, the workflow builder, accessibility, OpenAPI and browser authentication, Vite builds, and static file serving with Caddy and Docker Compose. Web client only."
---

# AREA Web Frontend

Work on the client in `web/`, its browser integrations, and the configuration for building and serving it. Consult the Go and Chi API contract and shared packages when integrating the web client. Keep changes scoped to the requested web work.

## Read before editing

1. Read the repository instructions and `docs/technical_choices/architecture-choice.md` if present. Consult the monorepo, web client, and deployment decisions in the working branch and check relevant ADRs.
2. Locate the active entry point, app manifest, lockfile, Vite configuration, and scripts. Follow existing conventions from a comparable screen, route, or test. Read the OpenAPI contract for changes that touch networking.
3. Distinguish documented plans from implemented components. When asked to initialise a missing component, use the agreed choices and create only what is needed. If an integration depends on an unavailable contract, identify the gap and proceed with the web work you can verify.

## Build and fix

- Make the change accessible through an entry point the app uses. Reuse existing components, styles, navigation, and TypeScript conventions. Keep state near its consumers and centralise HTTP calls in the project client.
- Handle the states the flow needs, including loading, error, access denied, empty, and confirmation. Preserve input after recoverable failures and prevent repeated submissions during a mutation.
- Use semantic HTML, labels, keyboard navigation, and visible focus styles. Keep translatable text in project catalogues and check the layout at narrow widths.
- For each network call, check the method, path, schema, expected statuses, and authentication. Use server data and state in the flow, handling supported variants and existing data.
- Keep changes proportional to the request. Reuse the existing router, data tools, styles, and test tools. Document a new dependency when the task requires one.

## Verify and review

- Run available scripts for the affected scope. Check the production build, lint, and TypeScript using the repository commands. Run relevant tests, cover the reported regression, and exercise the flow in a browser if available.
- For routing or hosting changes, open a nested URL directly, reload it, check a build asset, and confirm that a request to `/api` receives an API response. For authentication changes, also verify session expiry and the return flow.
- Prioritise functional regressions, contract mismatches, accessibility issues, and development versus production behaviour. Give the file and line, concrete impact, and a focused fix. Separate verified results from outstanding checks.

## Load relevant references

- [React UI and AREA workflow builder](references/react-interface.md) for components, forms, builder flows, i18n, and WCAG AA.
- [OpenAPI and browser sessions](references/api-session.md) for the generated client, authentication, mutations, and network states.
- [Vite, Caddy, and Docker Compose](references/vite-caddy.md) for local development, builds, and verifying the served SPA.
