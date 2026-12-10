# Customer-test release preflight report

**Status: RC2 built and verified/staged locally on Windows; Linux target installation and external deployment remain pending.** This report records the exact candidate and local evidence. The working tree was dirty at build time, so the artifact is identified by its receipt and source fingerprint rather than by a clean-tree claim.

## Preflight implementation checks

`tmp/customer-release-preflight/checks-receipt.json` records 12 verifier checks and 4 installer mock checks, with zero failures or skips. PowerShell helper checks passed; Bash and Python syntax checks passed; ScriptAnalyzer reported zero error-level findings; the implementation review reported no blockers. Initial logs showed a CRLF sidecar parsing issue and a `SECRET.ENV` suffix issue; both were corrected before final checks. An initial four-case installer mock run had two failing cases because the test fixture lacked the Linux systemd directory; after correcting the fixture, the final four-case run passed, without a production-code change. Six Go cross-builds and TypeScript/Vite builds for all three web apps passed; the web build emitted a large-chunk advisory. These are local checks, not target deployment tests.

The existing RC1 archive passed the verifier's `--legacy-rc1` verification-only mode. RC1 cannot be staged or installed by the new installer; this result does not verify RC2. The RC1 archive remained unchanged.

## Candidate and evidence

- Release label: `20261018-test-rc2`
- Archive filename: `dist/customer-test/kapsora-customer-test-20261018-test-rc2.tar.gz`
- Archive size: 42,317,657 bytes
- SHA-256: `5889749aa658c80caad6a2b3e4dc779d6907fce63e99be3fa8ea5cbc11be4f92`
- Digest calculation: build output agreed with a separate local `Get-FileHash` calculation; this is not publisher authentication
- Payload: 26 files (6 Linux binaries, 3 web apps, 10 deploy files)
- Source fingerprint: 1,818 files; SHA-256 `6190af20da103609e7a67f41980e806a0ac929460cafe1af00e46075e3200a9c`; working tree dirty; source fingerprint matched build; all six verified source hashes remained unchanged
- Archive and packaged verifier: verified; archive safely staged locally on Windows; cleanup confirmed by `cleanup-receipt.json`
- RC1 legacy verification-only result: passed with `--legacy-rc1`; no staging or installation; RC1 archive unchanged

Evidence files: `tmp/customer-release-preflight/archive-receipt.json`, `runtime-after.json`, `checks-receipt.json`, and `cleanup-receipt.json`.

## Required preflight result

Verifier and installer checks completed successfully; the archive was verified and staged locally on Windows, and the packaged verifier passed. The receipt records 26 payload files across the listed categories. Staging cleanup was confirmed by `cleanup-receipt.json`. No Linux target execution is recorded.

An archive SHA-256 comparison establishes byte integrity against the compared digest. The local build-output and `Get-FileHash` agreement does not establish publisher identity or authenticity. Before installation, the operator must obtain the expected digest through a separate trusted channel. No signature verification is claimed.

## Deployment outcome

- RC2 build and immutable archive receipt: recorded above
- Linux/customer target execution: not performed
- External deployment: not performed
- Application state after local work: API, Admin, Provider, Member, PostgreSQL, MinIO, ClamAV, and Mailpit healthy; recorded listeners unchanged
- Restart / migration / seed: none performed
- Staging cleanup: confirmed
- External customer test decision: **NOT READY pending evidence and environment acceptance**

This report does not claim that an external server was accessed, that an archive ran on Linux, or that customer testing was approved. The RC2 artifact and local receipts establish no Linux or customer-target result.
