# AREA Architecture

| Document | Project decision |
| --- | --- |
| [Frontend](frontend-choice.md) | React, TypeScript and Vite for the web builder. React Native and Expo for Android. Shared OpenAPI client and translations. |
| [Backend](backend-choice.md) | Go, Chi v5 and `net/http`. A modular monolith with separate API and worker processes, a River queue and a versioned OpenAPI contract. |
| [Persistence](persistence_choice.md) | PostgreSQL 18 and `pgx`. Relational constraints and transactions, with JSONB for variable node parameters. |
| [Additional requirements](additional-requirements.md) | Selected catalogue features, acceptance criteria, deployment and milestones. |

Both clients use the same API. Caddy serves the web application and proxies `/api`. Docker Compose runs migrations before starting the API and worker from one Go image. PostgreSQL and the worker stay on the internal network. Expo and Gradle produce the Android APK.

These documents draw on the AREA project specification, the technical stack report, and the repository's ADRs and prototypes.
