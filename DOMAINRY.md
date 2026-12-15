# Verdent Recorder

This source-owned product foundation was initialized by Domainry Plane v0.3.277.
For the developer-facing architecture, commands, and test Gate, read the root `README.md`.

## Backend layout

The Runtime entrypoint is `backend/cmd/runtime`. It exposes the side-effect-free `check` command and starts the single Runtime process. Private product code uses lightweight DDD layers first and business domains second: `internal/domain/<domain>` owns pure models and invariants, `internal/handlers/<domain>` owns application use cases over typed domain values, `internal/runtimebindings/<domain>` owns Runtime Record/map conversion and `ActionExecution`, and `internal/httpapi/<domain>` owns browser transport. Reports, Workflows, Schedules, Notifications, Integrations, Agents, and Bootstrap definitions remain split by business owner. Same-layer packages may reuse helpers below the same owner. Cross-owner implementation reuse requires a deliberately published support subpackage whose production package documentation contains exactly `//domainry:cross-owner-support`; never use that marker to create a generic shared bucket. Do not create an `internal/project` wrapper or global `business`, `common`, or `utils` package.

Domain code imports only the Go standard library. Handler logic never receives `runtimeext.Record`, Runtime query/mutation DTOs, open `map[string]any` storage shapes, `runtimeengine.Engine`, or direct side-effect clients. A storage-only CRUD route may use Engine directly only when no invariant or state transition exists; every named or invariant-bearing write uses a typed Action. Runtime remains the persistence, authorization, transaction, idempotency, and governed-effect owner.

## Domain predicates

Keep decisions in `backend/internal/domain` and `backend/internal/handlers` to at most three direct conditions. Express larger decisions as named boolean methods on the domain objects that own each rule. For example, `VoiceMatchResult.CanCheckReference` combines single-sample eligibility, source traceability and model compatibility. The same limit applies inside each method.

`scripts/verify-architecture.sh` runs `scripts/quality/backend-domain-predicate-gate.go` before local builds and Docker builds. The gate follows simple aliases and free-function wrappers and checks consecutive guards with the same boolean outcome together. For the focused regression, run `GOWORK=off go test ./internal/domain/recording -run TestCanCheckReference` from `backend`.

## Local run

Local development configuration lives in `deploy/development/runtime.env`. Run:

```sh
./scripts/run-local.sh
```

Runtime serves the compiled React SPA and all /api traffic from one process. Local development uses the existing `praxis_recorder` PostgreSQL database through `data/postgres/.runtime-dsn`. The startup check compares the installed project model against the current build before opening the database for writes. The local Enterprise SSO installation uses the `recorder_enterprise` schema and `data/postgres/enterprise/` storage. Keep the original `public` tenant isolated. See [enterprise login](deploy/ENTERPRISE_SSO.md) for initial setup.
The Recorder project's PostgreSQL requirement applies to local development and acceptance, including work that uses the Domainry Builder skill.
The protected shell verifies the backend through `GET /api/project/status`; it never claims a Runtime connection before that request succeeds.
Runtime authenticates once and publishes the resolved Identity SDK `RequestIdentity`. Keep the generated global login guard on the project router, and add the generated exact-permission guard to every business route using its owning domain constant. The Engine still owns record/data-scope and Action authorization.

Ordinary successful JSON responses are route-owned typed DTOs and are never wrapped in `code/message/data`. Ordinary HTTP failures must use `runtimegin.WriteError` or Foundation `httpresponse.WriteError`; their only wire shape is `code`, `message`, optional `params`, and `request_id`. Do not call `http.Error`, serialize `err.Error()`, define a project `ErrorResponse`, or hand-write error maps. File, binary, redirect, 204, and already-started SSE responses keep their native transport semantics.

## Build, verify, package

```sh
./scripts/build.sh
./scripts/verify.sh
./scripts/package.sh
docker build .
```

`verify-architecture.sh` is the project-local fast architecture gate: it runs the closed layout, business-owner import-boundary, Handler dependency-closure, and activated Agent streaming checks together. An activated Agent frontend must use `@domainry/agent-client`, one serialized monotonic-cursor queue, the owner projection for live/history, and one SSE stream without polling or a second chat transport. Non-atomic Agent tools declare an `ExecutionPlan` and synchronously call `toolsdk.ReportProgress`; only a truly indivisible tool may use `//domainry:agent-tool-atomic reason=<reason>`. `build.sh` and the container Go builder run these checks before compilation.

`verify.sh` adds the HTTP-response, aggregation, semantic-constant, and frontend source gates. It builds a temporary artifact, runs the Runtime `check` command, and runs the frontend and Go tests. Use the Runtime acceptance command in `README.md` for browser journeys against the existing local PostgreSQL database.

The generated local build never uses Plane as a module proxy. The one-time Foundation gate resolves the complete selected Domainry dependency closure together at `@latest` and commits the resulting `go.mod` plus `go.sum`; their concrete versions record the resolved state instead of a Plane-imposed version ceiling. Normal builds use `-mod=readonly` and respect the standard Go environment without overriding `GOPROXY`. For an absent module or an intentional upgrade, run `GOWORK=off go get <module>@latest`, commit the new dependency state, and reject any Domainry-module downgrade.

`package.sh` packages existing build output and does not run tests.

## Configuration scope

`deploy/runtime.env.schema.json`, `deploy/development/runtime.env`, and `deploy/production/runtime.env` contain global process configuration only. Both environments use the filename `runtime.env`, while values such as log paths remain environment-specific. Global database connections, upstream endpoints, service credentials, API keys, tokens, and secrets come from Kubernetes/system environment and are never hardcoded. Tenant/Workspace endpoints, usernames, passwords, OAuth material, tokens, secrets, and Connector settings remain owner-table data and are resolved dynamically for the current tenant; never move them into process environment.
