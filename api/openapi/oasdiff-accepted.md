# Accepted contract changes

The CI step "breaking changes against base" passes this file to `oasdiff --err-ignore`.
A change listed here was made on purpose and is allowed through once; every other
breaking change still fails the build. Add a line only together with the reason and the
date, and remove it after the change has reached the base branch.

## 2026-12-11 — document download address is a same-origin path

The download answer carries an authenticated path on the same origin, not an absolute
address, so its format is `uri-reference`. No client outside this repository existed
when it changed.

- POST /api/v1/documents/{documentId}/download the `url` response's property `format` changed from `uri` to `uri-reference` for status `200`
