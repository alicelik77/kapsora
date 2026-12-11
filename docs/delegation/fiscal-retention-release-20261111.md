# Fiscal and retention release checkpoint

`20261111-fiscal-retention-rc1` is **uploaded and readback-verified, not yet confirmed active**. The operator restart request is pending. Do not infer activation from the upload.

This release contains document retention/privacy corrections (migrations 000087/000088), optional operational telemetry, the explicitly unverified fiscal review inbox (000089), compact backoffice help/UI, and the Go 1.27.4 security correction. Subsequent matching-suggestion work in the workspace is not part of this artifact.

## Package evidence

- Build: `tmp/full-acceptance-20261110/project-fiscal-retention-release-build.log`, exit 0.
- Package: `tmp/bioindex-deployment/fiscal-retention-rc1-panel-package-verification.json`: static Linux amd64, Go 1.27.4, 2,122 source entries, safe source archive and successful extracted-source rebuild.
- Binary SHA-256: `c875cd66dd35d41bc16ab0af8e10c25ce737ac492737d57746235280f109a4b4`; 43,741,344 bytes.
- Source archive SHA-256: `ccee02beebc65551c694c376479ec73620cb3b56a2b5408a8d7151364cc77405`.
- Linux smoke: `tmp/bioindex-deployment/fiscal-retention-rc1-manual-linux-smoke.json`: health with unavailable database/scanner in 0.356 seconds, three embedded SPAs, uninitialized API 503, SIGTERM exit 0 in 0.016 seconds.
- SFTP: `tmp/bioindex-deployment/fiscal-retention-rc1-panel-upload-receipt.json`, 2026-11-11 20:47:03 UTC. Authorized site program replaced atomically; mode 755; remote bytes read back; previous verified binary retained; public directory unchanged. Supplied deployment credentials were checked absent from binary/source archive.

## Verification boundaries

[Retention verification](project-retention-verification-20261111.md), [fiscal verification](fiscal-inbox-verification.md), and [toolchain security](project-toolchain-security-20261111.md) retain the exact test scopes and environments. The fiscal lifecycle uses real local HTTP/auth/database/storage with a deterministic scanner; its browser layout receipt uses synthetic responses. Separate required-live ClamAV/MinIO checks passed locally. These do not prove deployed storage profiles, fiscal signature validity, institutional acceptance or capacity.

After restart, verify active version/assets, readiness and the targeted authorized fiscal/retention paths. The previous rc2 binary is preserved, but its schema ceiling predates migrations 87–89: copying that binary back is not by itself a valid database rollback. Never reset schema versions or remove pending deletion evidence to force rollback.

The broader M8 local work remains tracked in [the fiscal local completion plan](../plan/fiscal-local-completion-20261111.md). Accounting integration, backup work and live MEDIGAP connectivity remain outside this execution scope.
