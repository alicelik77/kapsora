# Controlled customer-test release assessment

Date: 2026-10-17. Astra (`gpt-6-astra`) planning assessment; no deployment, tests or service operations performed.

## Readiness decision

The existing local synthetic demonstration is available for a guided presentation. The customer-demo guide and API-only checkpoint support that bounded claim; they do not establish a remotely accessible customer environment. ROADMAP records substantial local PC-01–04 and finance acceptance, while WP-I10-05 still lacks a named pilot owner/group. A promised delivery date or completion percentage would be invented without the target environment and agreed test scope.

Use **controlled customer testing with synthetic data and named users** as the next release target, distinct from production use, full MVP completion and signed pilot UAT. Stop opening discretionary security slices after the concrete password-change consistency issue and one consolidated release checkpoint. Newly reproduced material defects can still block; an unexamined backlog heading alone should not create an endless prerequisite chain.

## Release gates for this limited test

1. Close the password-change consistency reproduction/fix and its focused regression report; no unresolved confirmed high/critical security or material data-integrity defect may be silently waived. Record remaining reviewed limitations (including limiter outage behavior) and identify any responsible-owner decision actually needed.
2. Identify a small named customer group, accountable test contact, agreed synthetic journeys and exclusions. This is test scope/coordination, not a demand for full institution UAT before testing can begin. Prefer the already working program/member/provider/financial demo flows; do not make every WP-I10-05 journey mandatory for the first cohort.
3. Choose the delivery mode. Guided local demonstration already has a runnable route. Independent external testing needs a designated isolated environment, reachable HTTPS address, correct cookie/origin/trusted-proxy settings, persistent DB/object storage, scanner availability and restricted unique test accounts. No production/personal data or shared local demo passwords. Provisioning/hosting is not authorized merely by this assessment; user designation is required before external deployment.
4. Produce one frozen release candidate and execute a consolidated automated smoke on that exact environment: login/logout/password change, intended role reads and one agreed write journey, denial boundaries, upload-to-scan/download behavior if included, and persistence across controlled app restart. Record environment/version and test results; use relevant existing tests, not an automatic full new security review. Final guide links and known limitations must match the deployed scope.
5. Supply a short test pack: accounts delivered securely, scenario/expected-result sheet, exclusions, feedback channel, named support owner and an operational reset/recovery procedure for this synthetic test environment. Confirm the operator can recover its test data; this is bounded test-environment recoverability, not the previously deferred full production DR program.

Manual owner UI walkthrough remains deferred; do not claim it passed. Automated smoke plus disclosed UI limitations can support this restricted test release if the owner chooses that scope. Full signed UAT follows participant testing and is not logically a prerequisite to giving participants a controlled test build.

## Separate later gates

The October 30 health calendar proof remains genuinely date-bound; exclude that scenario from an earlier test or wait until its real date if it is part of promised scope. M8 fiscal and M9 accounting integrations remain deferred and must be disclosed, not called complete. Real institution imports, bank/ERP/source contracts, comprehensive production load/recovery, actual deployment security review, authorized external penetration testing and signed institutional UAT remain requirements for their wider pilot/production milestones. This assessment does not waive them or claim the full master-plan MVP is complete.

## Finite execution sequence

A. Complete the separately planned password-change consistency package.
B. Prepare the release candidate/test pack and collect only the missing target/group/scope decisions while useful local work continues.
C. Once the environment is designated, execute one consolidated release checkpoint, fix only release-blocking defects, and issue a clear READY/NOT READY decision for the agreed synthetic cohort.

No evidence supports a calendar commitment yet. The useful delivery commitment is this finite sequence and explicit blockers, rather than promising that all security backlog items must finish first. The root should ask the owner for environment/access preferences only when needed to make the release concrete, and should distinguish a product defect from an external input.
