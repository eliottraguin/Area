# PostgreSQL and Migrations

## Data model

- Use PostgreSQL as the source for persistent data. Follow the schema and version in use. The architecture targets PostgreSQL 18 and describes prototypes on PostgreSQL 17. Check the Compose version before using version-specific features.
- Model accounts, subscriptions, workflows, and runs with appropriate relationships, keys, and constraints. Use JSONB for variable definitions or parameters where the model calls for it. Document the format and how older data is read.
- Give each module ownership of its tables. When another module needs data or an action, use the owner's interface. Scope private queries and mutations to the verified identity and resource.

## Write SQL and Go with pgx

- Reuse the process's pgx pool. Parameterise queries, pass context, and handle missing rows, expected conflicts, and read errors. Close rows and check their error. Use a unique constraint or atomic operation for invariants that must hold under concurrency.
- Use one transaction handle for operations that must succeed together, including River InsertTx. Ensure rollback can run after request cancellation and check the commit result. If the commit outcome is uncertain, make retries safe with a stable identifier or the agreed deduplication mechanism.
- Keep transactions short. If multiple workers must coordinate a token refresh, use the agreed lock or reservation and bound the remote call. Define failure and recovery behaviour.
- Write queries in their designated source. If the project uses sqlc, edit the SQL files and regenerate with the repository command. Check actual access patterns before adding indexes.

## Evolve and verify the schema

- Use the selected migration tool, such as Goose or golang-migrate. Preserve existing data. For deployments that support rollback, keep affected versions compatible by expanding the schema, migrating the data, and removing old elements in a later release. Verify runtime and migration role privileges.
- Run migrations on an empty test database and a representative pre-change database. Test new constraints or transactions against real PostgreSQL, including concurrency and rollback when relevant.
- Account for sensitive data and River jobs when backing up or restoring the database. Verify recovery in an isolated environment, consider which jobs may restart, and document retention.

- [AREA persistence ADR](https://github.com/eliottraguin/Area/blob/main/docs/adr/0002-persistence-engine.md)
- [pgxpool](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool)
