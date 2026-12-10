# I10-03 backup runbook correction — C3

Date: 2026-11-10. Status: **documentation correction complete; no backup or restore was executed.**

## Corrections

- Replaced the runbook's incorrect RPO 15-minute/RTO 4-hour values and attribution to baseline §31 with the normative **RPO ≤5 minutes / DR RTO ≤2 hours** target from baseline v1.2 §30.4 (`docs/baseline-v1.2/KAPSORA_Teknik_Proje_Dokumani_v1.2.md`, lines 2405–2406). The runbook now says a target is not evidence and actual loss/time must be measured.
- Separated the bioindex.net CelikPanel profile (one `server` program, local `$HOME/storage` files, panel environment, operator-managed PostgreSQL) from self-managed Linux/systemd plus pgBackRest and optional MinIO/S3 procedures.
- Added an isolated rehearsal sequence that names a source checkpoint, restores only into separate DB/file targets, checks path/key/schema/document consistency before application startup, keeps job/outbound activity isolated, records measured times and preserves the source. It gives no invented shell command and does not imply the app performs operating-system/database-backup operations.
- Marked in-place pgBackRest restore as a separately managed production procedure and explicitly cautioned that its service-stop/data-directory commands must not be used on the CelikPanel target. Correct encryption-mode and key requirements remain; no secret values are recorded.

The owner-deferred Ubuntu/systemd/full-DR scope in [WP-I10-03](WP-I10-03-operations-recovery.md) remains deferred. No backup schedule, PITR, restore drill, production RPO/RTO result, or owner decision changing the deferral is claimed. The runbook references the actual [CelikPanel profile](../runbooks/deploy-celikpanel.md) and [bioindex.net setup](../../BIOINDEX-SUNUCU-KURULUM.md).

## Verification

The numeric target was checked against baseline §30.4; profile details were checked against the CelikPanel and bioindex.net deployment guides. `git diff --check` passed for the runbook and this report. No commands against databases, backup storage, keys, services or hosts were run.
