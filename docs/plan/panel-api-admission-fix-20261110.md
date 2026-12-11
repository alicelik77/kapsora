# Panel API admission correction — 2026-11-10

Planning: Astra. Implementation/review: Sol. This is a bounded correction for an observed hosted HTTP 503 during ordinary invoice UI/document work, not a capacity benchmark or a change to the 512 MiB deployment limit.

## Problem and scope

`internal/app/server/server.go` creates `state.slots` with capacity four. `state.serve` immediately returns plaintext `busy` when all four are occupied. A normal browser issues several reads together; concurrent users or uploads make this an ordinary UI failure. The rejection occurs before API middleware, so it lacks the application's Problem response and retry guidance. Before initialization, API routes also return plaintext `not ready`.

Keep active handler concurrency at **four**, the shared PostgreSQL pool cap at six and the memory/runtime limits unchanged. Allow a small bounded wait for ordinary bursts. Do not add global client retries, especially for mutations; do not raise server concurrency or buffer uploads; do not bypass authorization, session, CSRF, rate limiting or idempotency middleware. Server admission remains outside the existing API handler.

## Minimal implementation

Use a small package-private admission helper, ideally in `internal/app/server/admission.go`, owned by `state`. Construct it in `Run` with named panel constants: `active=4`, `pending=16`, `maxWait=2*time.Second`. Tests may instantiate smaller limits and timeouts through the private constructor. No new environment settings are needed for this correction: the existing panel profile already hardcodes active concurrency and resource caps. Making these values operator-configurable now would require validation/documentation/rollout work without evidence for different production values.

Admission algorithm:

1. Check the request context before taking capacity. If already canceled or expired, return without invoking the API handler.
2. Attempt a nonblocking active-slot acquisition. On success, recheck context, then defer slot release around the existing handler.
3. If active capacity is full, attempt a nonblocking pending-token acquisition. If pending is full, immediately emit the overload Problem response. At most 16 requests wait inside this gate.
4. With a pending token, wait for an active slot, caller cancellation/deadline or the two-second admission timeout. Release the pending token on every exit, including successful acquisition. Stop/cancel the timer on exit. Do not create a goroutine per waiter, consume the request body or prefetch any data.
5. If a slot and cancellation/timeout become ready together, recheck the caller context and admission deadline after acquiring the slot and release it without calling the handler if either has already expired. The admission deadline governs waiting only; it must not become the downstream handler's context deadline. Pass the original request/context to the handler.
6. Active-slot release must be deferred so normal return and unwinding release it. No FIFO fairness guarantee is required for this small semaphore correction; do not introduce a scheduler goroutine or unbounded queue to obtain fairness.

The guarantee is no handler entry for a request already canceled/expired at the admission check. Cancellation that arrives after handler entry uses existing downstream context handling; no gate can roll back a handler that already began. For caller cancellation, return without attempting a new response to an abandoned client. For server queue timeout/full, respond 503. A canceled request must never be treated as permission to retry a mutation.

`http.Server` still owns sockets and request goroutines outside the gate. The 16-token limit bounds waiters admitted by this gate; it is not a claim that total connections/process memory are bounded solely by this helper. Waiting requests must hold no new body buffer or database connection. Existing read/header/write timeouts remain unchanged.

## Response contract

Use `httpx.WriteProblem` for API-only admission failures, with HTTP 503, existing code `SERVICE_NOT_READY`, an explicit stable generic service-unavailable Problem type and a safe Turkish title. Existing Turkish/English code mappings already provide user-facing retry text. Add `Retry-After: 1`; `WriteProblem` already sets `application/problem+json` and `Cache-Control: no-store` and uses the path without the query for instance. Do not expose queue counts, internal errors, credentials, body snippets or diagnostic details. Do not add a new problem code merely to distinguish initialization versus congestion.

Use the same JSON/retry contract for `/api` and `/api/...` before initialization. Keep `/health`, `/health/live`, `/health/ready`, unknown `/health/*` and static routes on their existing paths outside admission. In particular, health readiness text is not the API Problem contract and need not change. Because admission precedes API request-ID middleware, do not claim every gate failure already has an API trace ID; adding logging/request-ID architecture is outside this correction.

## Required focused tests

Prefer blocked test handlers, explicit entered/release signals and atomic active/max counters to timing sleeps. A short timeout may be injected for timeout-specific tests. Each goroutine must terminate under a test deadline; cleanup releases all blocked handlers even on failure.

| Test | Required observation |
|---|---|
| Four active plus ordinary burst | Hold four real test-handler entries, launch a bounded burst behind them, then release capacity. All noncanceled requests eventually complete successfully; observed active handlers never exceed four. The old immediate-rejection implementation should fail this test. |
| Pending bound | Hold all active and pending capacity, then issue another request. It quickly returns 503 without handler entry, valid Problem code/status/content type/no-store and `Retry-After: 1`. |
| Queue timeout | Keep active capacity occupied beyond injected wait limit. Queued request returns the same 503 contract; pending capacity is immediately reusable. |
| Queued cancellation | Cancel a request known to be queued. It exits promptly, never enters handler and releases pending capacity. Release active work and prove subsequent requests still enter normally. |
| Caller deadline | Request deadline shorter than queue timeout wins. No handler entry, both capacities remain usable. Include already-canceled/expired requests when active capacity is free. |
| Cancellation/acquisition boundary | Coordinate capacity release and cancellation; the helper must check context after acquisition and never leak an acquired slot. Repeat a bounded number of times with race detector where supported. Do not demand cancellation that occurs after actual handler entry retroactively prevent entry. |
| Handler completion/unwind | A completed handler releases active capacity. If helper unit testing includes a recovered panic around the call, verify defer releases its slot without introducing a new production recovery layer. |
| Health/static bypass | While API capacity and waiters are saturated, liveness returns 200; initialized readiness reaches its test handler; unknown health route remains 404. Static routing remains independent. |
| Initialization | `/api` and an `/api/v1/...` path before initialization yield 503 Problem/no-store/Retry-After without waiting; preinitialization health behavior stays intact. |

Run focused `go test ./internal/app/server` selecting admission/health/listener/static tests; run Go race checks for the concurrency tests if the environment supports them. Do not invoke the opt-in full load smoke to validate this bounded behavior. Compile/test relevant app wiring after integration. Tests use synthetic `httptest` handlers and do not need database or hosted load.

## Release and hosted verification

Root already has an unuploaded import-fix RC1 candidate. Build a new immutable RC2 candidate including both the proven import ETag fix and admission correction; retain the previous artifact. Validate packaging/source/hash checks, then use the established deployment and activation path. Until the new version is active, further hosted busy responses still come from the old release.

After activation/readback, repeat a small normal invoice UI read burst with the synthetic cohort while another authorized test flow performs its document operation; inspect statuses and browser errors, then complete/retry the affected business step with normal idempotency/ETag rules. Confirm health/readiness and deployed release. If the test intentionally fills the queue, restrict it to a disposable local server; no hosted saturation is needed. Report this as observed burst handling and bounded admission correctness, not user-count capacity, throughput, a stress-test result or proof of the 512 MiB peak.
