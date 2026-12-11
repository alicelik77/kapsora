# C4 synthetic local-profile restore rehearsal

Date: 2026-11-10. Status: **disposable native rehearsal passed**. This is an offline logical backup and restore of synthetic data on the local Windows PostgreSQL 18 and LocalStore profile. It is not PITR, a production RPO/RTO measurement, a hosted restore, or M10 full disaster recovery acceptance.

## Owned checkpoint and commands

The [test harness](../../internal/platform/recoverytest/rehearsal_test.go) creates two distinct random `dbtest` databases and one `t.TempDir` tree containing separate source and destination LocalStore homes plus the archive. The last source write precedes the checkpoint timestamp. LocalStore is closed before copying either file or dumping the quiescent source. No application server, worker, scheduler, outbound job or hosted database is used.

The synthetic rows are one tenant, one person, an identifier type and AES-GCM-encrypted `party.person_identifier` with a fresh in-memory 32-byte test key and blind index; three `document.object` rows (canonical CLEAN secure, CLEAN dedup alias sharing its key, and PENDING quarantine), one version, one logical link, and one exact-string audit checkpoint marker. Two opaque LocalStore files contain synthetic bytes in separate secure and quarantine buckets. No financial ledger or payment is seeded or claimed as verified.

`pg_dump -Fc -f <owned archive>` reads the source. The destination is separately provisioned by `dbtest`. Before clearing its migrated application schemas and before invoking restore, the harness checks distinct random `dbtest` names, matching parsed URLs, and `current_database()` from both live admin pools. It clears schemas **only in the verified destination**. `pg_restore --clean --if-exists --no-owner --exit-on-error -d <owned destination> <owned archive>` restores the source archive. PostgreSQL host, user, database and password are passed in child process environment variables; no connection URL or key is put in command arguments or receipt. Owned-path checks reject lexical escape and existing symlink/reparse components, including a present leaf or a parent of a missing suffix. They do not simulate a concurrent local process swapping a path after inspection. `dbtest` and `t.TempDir` clean up, and a final cleanup callback verifies that both database names and the temporary tree no longer exist.

## Initial corrected native receipt

The final run was `go test -p 1 ./internal/platform/recoverytest -run '^TestSyntheticLocalRestoreRehearsal$' -count=1 -v` after the repository's `Import-DotEnv`, without credential output. It passed in 10.97 seconds. The source was `kapsora_test_1ee1ea9e`; the separate destination was `kapsora_test_11c719ee`.

| Event or artifact | Evidence |
| --- | --- |
| Quiesced checkpoint | 2026-11-10 04:18:42.3127645 UTC |
| Dump start / end | 04:18:42.3185002 / 04:18:42.7008656 UTC |
| Restore start / first verified usable | 04:18:43.5534448 / 04:18:46.2487119 UTC |
| Restore-to-verification elapsed | 2,695 ms |
| Archive SHA-256 | `e4405e30126f841d954049d95e21e8d25541a2355015984bcd3dd11d39d273e7` |
| Secure file SHA-256 | `387314258b79cd96c352377465410091c22c297a95767892a71659e173a0cd31` |
| Quarantine file SHA-256 | `b6b25bc2c3d6d87e7f9bc76039645a6e25e889dfea87ff12acae678fc54e117a` |

The destination retained the exact encrypted envelope and recovered its synthetic plaintext with the correct test key. A different random key was rejected. Canonical/alias keys, CLEAN/PENDING statuses, file hashes, version, logical link, person and exact audit marker matched the source checkpoint. Corrupting then removing **only the destination secure file** caused hash/read validation to reject both states. The **selected source encrypted row and two source file hashes** remained unchanged; this is not a whole-source-database comparison. The final callback verified both disposable database drops and the temporary tree removal.

The first draft attempt failed because restoring over an already migrated disposable target hit a PostgreSQL partition constraint drop conflict. The harness now clears only the verified owned destination schemas before restore. The 10.97-second pass above predates the added live-identity and path guards; the guarded rerun is recorded separately below.

## Guard follow-up

The independent review required a live `current_database()` check before destination schema clearing and restore, exact random `dbtest` name matching, and link-aware path checks. Those guards are implemented in the test harness. The child PostgreSQL utility receives URL-derived connection fields in its environment after inherited `PG*` settings are removed. The guarded native command, with the repository's `Import-DotEnv`, passed in **11.04 seconds**: source `kapsora_test_54ea1828`, distinct destination `kapsora_test_f34f3ffd`, archive SHA-256 `c127f693f1dbd25c20bc483b4fe3c81fc015d56dc8e871911203bc198aad6e06`, and restore-to-verification elapsed **2,637 ms**. Its receipt reports correct-key recovery, wrong-key rejection, corrupt and missing destination-file rejection, and unchanged **selected source artifacts**; the cleanup callback passed. This is a second local synthetic run, not a replacement for the first attempt's failure record.

The no-database path guard run passed lexical escape and missing-descendant checks. The Windows symlink-negative case **skipped** because the local Windows process could not create a symlink. An independent reviewer accepted the guard delta without blockers. To exercise the symlink cases on a platform that supports them, root cross-compiled the exact test source for Linux amd64 with CGO disabled and ran `^TestCheckedOwnedPathRejects` under WSL/Arch Linux; both the escape-link and existing-link cases passed with no skips (`tmp/bioindex-deployment/continuation-c4-linux-guards.log`, exit 0). This verifies Linux symlink controls only; it does not establish Windows junction behavior. Focused `go vet`, repository-pinned lint (zero issues), `gofmt`, and `git diff --check` passed on the guarded source.

This checkpoint proves only a quiesced, synthetic local-profile logical restore with those selected rows and files. It does not measure concurrent-write loss, WAL/PITR, external object storage, actual financial ledger recovery, hosted deployment, or production service restart.
