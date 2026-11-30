# Go HTTP Server, Chi, and OpenAPI

## Add or change a route

- Reuse the product's Chi router constructor and register the method, path, and groups in the appropriate place. Apply identification, permissions, logging, and timeout middleware at the correct scope. Configure server limits and graceful shutdown at the entry point.
- Use Go structs dedicated to HTTP exchanges. Limit JSON body size and distinguish malformed bodies, invalid input, and business rule violations according to the contract. Validate parameter types and limits. Handle unknown fields as the contract specifies.
- Keep the handler focused on the request, access checks, service call, and response. Derive ownership from the verified identity. Validate invariants in the domain module. Map domain errors and middleware rejections to consistent statuses and JSON bodies.
- Return the declared status, content type, and schema. For operations that enqueue a run, send the acceptance status, such as 202, after commit. Include the run reference if the contract calls for it. Keep internal causes in appropriate logs or traces.

## Maintain the OpenAPI contract

- Identify the source file and publication procedure. If the team has yet to decide, start with a version-controlled openapi.yaml and keep implementations on Chi. Use oapi-codegen, a documentation UI, or other tools according to project decisions.
- Describe parameters, bodies, authentication, statuses, content types, and response schemas, including errors. Serve the spec and browsable documentation at the documented paths. For breaking changes, identify affected client calls and coordinate updates.
- Test the route on the real Chi router with net/http/httptest. Compare actual responses with the spec using the contract suite, such as kin-openapi if adopted. Verify relevant validation, authentication, and authorization errors. Introduce a deliberate status or body mismatch in a local test to confirm the check fails.
- For POST /workflows, test authenticated creation, an invalid request body, and a business rule rejection. Verify that client catalogues and models match the API.

- [Chi](https://github.com/go-chi/chi)
- [Go HTTP testing](https://pkg.go.dev/net/http/httptest)
- [kin-openapi](https://github.com/getkin/kin-openapi)
