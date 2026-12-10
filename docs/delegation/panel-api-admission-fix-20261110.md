# Panel API admission fix — local implementation evidence

Implemented `docs/plan/panel-api-admission-fix-20261110.md` in `internal/app/server/admission.go`, `admission_test.go`, `server.go`, and `server_test.go`. The panel uses four active API handlers, 16 pending tokens, and a two-second maximum admission wait. The gate does not read request bodies or alter the downstream context. A canceled caller never enters the handler after the gate's cancellation check. Health/readiness and static paths bypass the gate.

Full queue and queue timeout return `httpx.WriteProblem` with HTTP 503, `SERVICE_NOT_READY`, stable `generic/service-unavailable` type, safe Turkish title, `application/problem+json`, `Cache-Control: no-store`, and `Retry-After: 1`. `/api` and `/api/...` before initialization use the same contract, except that an already-canceled caller receives no new response; health readiness remains on its existing text response.

## Focused verification

| Command | Result |
|---|---|
| `go test ./internal/app/server -run 'Test(Admission|Health|Listener|Static|Embedded)' -count=1 -timeout=90s -v` | PASS, 13 tests |
| `go test ./internal/app/server ./cmd/server -count=1 -timeout=120s` | PASS; `cmd/server` compiles and has no tests |
| `go test ./internal/app/server -run 'TestAdmission(ReleaseAndCancellationBoundary|FourActiveAndOrdinaryBurst|PendingBoundAndProblemContract|QueuedCancellationAndDeadline)$' -count=20 -timeout=120s` | PASS, repeated boundary/burst/cancellation checks |
| `go vet ./internal/app/server` | PASS |
| `powershell -NoProfile -ExecutionPolicy Bypass -File scripts/lint.ps1 run ./internal/app/server` | PASS, pinned linter, 0 issues |
| `go test -race ./internal/app/server -run 'TestAdmission' -count=3 -timeout=120s` | BLOCKED: Go requires CGO; this Windows environment has no GCC or Clang |

The tests use `httptest` handlers with held entries and explicit release signals. They verify an ordinary queued burst succeeds with at most four concurrent handlers; a full pending queue and queue timeout return the Problem response; pending capacity is reusable; queued cancellation and caller deadline exit without handler entry; already-canceled requests do not take free capacity; the cancellation/acquisition boundary and panic unwind release slots; and health, readiness, unknown health, static, and initialization paths retain their intended behavior.

No PostgreSQL, local running API, hosted release, deployment, or hosted burst test is claimed by this evidence. The root lane owns independent review, release packaging, activation, and hosted readback.
