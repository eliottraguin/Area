# AREA Persistence Technology Selection

**Decision.** Use PostgreSQL 18 with `pgx` for the target deployment. The prototypes ran on PostgreSQL 17. The relational model stores accounts, connections, workflows and runs. JSONB stores variable node parameters. River uses the same database as the business data.

## Criteria and alternatives

The API, hooks and worker write concurrently. The storage layer must protect personal data, deduplicate events, keep each run consistent with its job, and support recovery after an incident.

| Engine | Weighted ADR score | Benefit for AREA | Trade-off |
| --- | ---: | --- | --- |
| PostgreSQL | 98/105 | Relational constraints and transactions, concurrent writes, JSONB, and transactional job insertion with River | The team operates a database server and maintains migrations and backups. |
| SQLite | 69/105 | Embedded ACID database with single-file recovery | A single writer at a time. Sharing a file across separately deployed roles adds contention and deployment constraints. |
| MongoDB | 77/105 | Flexible documents and fast job processing in the prototype | Relational account data is less direct to model. Multi-document transactions and durability settings add operational work. |

The rubric covers ACID properties, concurrency, idempotency, modelling, security, Docker operations, the Go ecosystem, job queues and learning effort. [Detailed scoring and analysis](../adr/0002-persistence-engine.md#scoring-0-to-5-weighted)

## Prototype results

The prototype ran five trials covering deduplication, concurrent writes, job claiming and database process crashes. All three engines produced the expected 5,000 distinct events. At 16 goroutines, PostgreSQL averaged **9,929 writes per second**, SQLite with one connection **866**, and MongoDB with `j:true` **7,777**. MongoDB processed 10,000 jobs in 8.3 seconds compared with 18.2 seconds for PostgreSQL. After a forced container shutdown, PostgreSQL, SQLite in the tested mode and MongoDB with `j:true` retained all acknowledged writes. MongoDB with `w:1` lost 123 acknowledged writes on average.

The measurements use a minimal schema, one machine and documented engine settings. The shutdown models a process crash. Physical disk failure and power loss remain outside the experiment. The persistence prototype used an experimental queue. The architecture prototype covers River insertion and worker recovery. [Protocol, commands, results and limits](../adr/0002-persistence-engine.md#practical-evidence-poc) · [Benchmark code](../../benchmarks/persistence) · [River prototype](backend-choice.md#9-practical-evidence-poc)

## Security and operations

- Use parameterised queries, uniqueness constraints for deduplication and short transactions. Each module owns its tables. Other modules use its ports.
- Store revocable opaque sessions on the server. For SEC-CRYPTO, the connections module encrypts tokens before writing them with a key held outside the repository and database. Runtime and migration roles have distinct privileges. PostgreSQL stays on the internal network.
- The `migrate` role prepares the schema before `api` and `worker` start. Goose and golang-migrate remain candidates. The team still needs to decide whether to adopt `sqlc`. Keep migrations compatible with the previous image throughout the rollback window.
- For SYS-BACKUP, encrypt dumps, store them outside the PostgreSQL container and test restoration of both the data and the queue. For SEC-GDPR, document how run and backup retention interact.

PostgreSQL combines concurrent writes, a relational data model and one transaction for business data and jobs. The API and worker share a database that the team must operate and be able to restore. [Additional requirements](additional-requirements.md)
