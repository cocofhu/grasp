# Complete the HTTP route contracts

- Date: 2026-12-09
- Scope: server probe and maintenance handlers, workflow node handlers, mounted proxy contracts, the OpenAPI compatibility check and generated TypeScript definitions
- Change: Record the existing probe, maintenance, artifact diagnostic, node dialogue and CONNECT routes in OpenAPI. Give the ordinary JSON handlers named response types while preserving their existing status codes, bodies and content types. Validate the four CONNECT operations alongside the ordinary OpenAPI 3.0.3 operations and generate their TypeScript declarations from the same specification.
- Reason: Keep the route inventory and frontend contract aligned as the last #1473 routing exceptions are removed.
- Verification: Replay the original route requests and responses against Gin. The route guard accounts for all 350 methods across 113 mounted prefixes. The pinned OpenAPI compatibility check passes, the four CONNECT contracts pass the additional validation, and the 986,351-byte ordinary TypeScript output for the preceding specification remains identical.
