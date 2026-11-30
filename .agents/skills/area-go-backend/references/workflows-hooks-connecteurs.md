# Workflows, Hooks, and Connectors

## Define and run a workflow

- Validate AREA's rules at save time. Support one trigger, a sequence of reactions, and at most one condition with two terminal branches that never nest or merge. Allow variable reaction counts. Apply the project's rule for empty branches.
- Declare node outputs. Verify that references point to declared outputs available on the execution path. Resolve values as data. Define behaviour for missing values, invalid types, and failed steps.
- Reuse connector types and the registry. Generate the catalogue from that metadata, for example as about.json if selected. Keep stable connector identifiers and document parameters, outputs, and permissions.

## Detect events and call services

- For webhooks, verify the source through the provider's mechanism, validate the event type, and locate affected workflows. For polling, persist a cursor per trigger, handle pagination, and stay within quotas. Use the same transactional deduplication for both approaches.
- Choose a stable event identity scoped to the provider and workflow. Persist the event, run, and job together according to the project model. Advance the cursor only from durable state so recovery can find unprocessed events.
- Keep tokens and private parameters within the connector boundary. Apply least privilege, timeouts, and response limits. Translate provider errors for the engine. Follow the retry policy for quotas and transient failures. Restrict outbound destinations according to project policy.
- Verify the full flow with an authorised test account and environment. Simulate late responses, errors, duplicates, and lost connections. Compare actual statuses and outputs exposed to clients with the contract.
