# C5 local document-byte authority checks

Date: 2026-11-10. Status: **focused local native verification passed**. This report covers the bounded router-level authorization checks in [the test source](../../internal/app/api/local_document_bytes_authority_test.go). It is post-RC3 local evidence; no release or hosted behavior is claimed.

## What the checks establish

The tests exercise document-byte access through the real API router with authenticated signed-cookie sessions and persisted grants. A member with a current person grant can read the exact CLEAN document bytes. The response digest matches the stored fixture, and the response uses `no-store`, `nosniff`, PDF content type, and attachment disposition. The returned route contains no storage key or bucket name.

Refusal cases assert zero calls to object-store `Open` and no protected payload in the response: another person without the grant, a different tenant, an unauthenticated request, a revoked session, a revoked current person grant after the download route was issued, a malformed document ID, and a `Range` request (416 with `Content-Range: bytes */*`). Restoring the person grant restores the positive control.

For a linked medical report, access succeeds while the clinical grant is current. Revoking that grant blocks the previously issued route before byte access; restoring a valid clinical grant re-establishes the positive control. A PENDING quarantined document is refused with 409 `DOCUMENT_NOT_SCANNED`; a purged document is refused with 409 `DOCUMENT_PURGED`. These cases establish current-authority checks and selected status responses at the tested API path.

## Verification and boundaries

The final focused native test run passed both tests in 7.240 seconds. `go vet` and `git diff --check` passed on the reviewed changes. The fixtures directly set synthetic document rows to CLEAN/PENDING and use a temporary LocalStore, so this is not scanner, S3, upload/PUT, expiry-matrix, or full document-workflow acceptance. It does not claim every authorization permutation or production deployment behavior.
