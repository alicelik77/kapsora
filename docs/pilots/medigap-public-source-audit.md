# MEDIGAP public-source audit: Isbank and VakifBank

**Fetched:** 2026-10-12 22:43-23:01 UTC (2026-10-13 in Europe/Istanbul). **Scope:** public Medigap home pages, each official `Facility.htm` service index, all same-host static `.htm` pages linked from those indexes, linked type/code tables, same-document model anchors, the exact advertised VakifBank PDF guide URL, and the Isbank `/Videos` index linked from its home page. The guide link returned 404, so its document contents are unavailable. Of the 18 indexed video sources, only the `İcmal Oluştur` clip was subsequently fetched and visually sampled; the other 17 binaries were not fetched. No sign-in, session creation, service endpoint call, sample executable/archive download, FTP access, helpdesk ticket, or account action was attempted. Sample code blocks, credentials, and tokens are not reproduced here.

This is a bounded public-source comparison. It does not establish current bank rules, contracting identity, integration authorization, institution acceptance, or bank-global endpoint absence. Interpretations are labeled. The PDF is separately catalogued in the [47-page rule catalogue](isbank-rule-catalogue.md); this audit adds public service-contract material outside that PDF.

## Findings

Both public Facility indexes returned HTTP 200. Each has 24 links before the final e-invoice-save entry: 22 service operations plus the HealthDesk and FAQ support pages. The separately listed `SaveHealthFacilityInvoice` is the 23rd service operation. The service operations are session start, eligibility read, admission add/query/cancel, service-card add, follow-up-service query/cancel, invoice add/query/cancel, report add/query/cancel, three print operations, four asynchronous job operations, document-name creation, and e-invoice-number save. The indexes link to no operation named for icmal/batch creation or listing. The linked invoice-query contract exposes an icmal-number response field; the Facility revision history says that field was added in revision 1.8 dated 13 October 2023.

The two Facility indexes and all 31 distinct linked document/table pages were byte-identical in this fetch: 32 paired static pages total, all HTTP 200 and with matching SHA-256. Comparing same-level Medigap homes, Isbank `/` and VakifBank `/medigap/` have the same generic Medigap title, version footer, and broad help/FAQ content, but are not byte-identical: Isbank alone shows an outbound port 7123 instruction and a help-video navigation item and section. This is a public-page content difference, not evidence of a bank-specific contract rule. The separately fetched VakifBank outer root `/` names the Vakiflar Bankasi retiree and health foundation and links Medigap, member, and pharmacy applications; it is not the Medigap home and is kept as outer-site context. None of these pages decides which legal entity contracts with, funds, or pays a particular facility.

No public method-page batch-count minimum/maximum was found in the reviewed Facility indexes or linked method pages. The PDF separately gives regular icmal size 50-100 and a conditional following-month exception. These are distinct evidence sources. The method-list observation is not a claim that no icmal feature exists anywhere in either bank's systems.

## Public site identity and fetch ledger

| Page | HTTP | Bytes | SHA-256 | Observed content |
|---|---:|---:|---|---|
| [Isbank Medigap home](https://medigap.isbank.com.tr/) | 200 | 13,970 | `2c3ce9eaf3d4709e602cdd42c7dc5ba31219efe267468f659741538e67c56337` | Medigap outpatient/inpatient system, help area, version 1.8.11 footer; legacy browser/runtime and support instructions. |
| [VakifBank Medigap home](https://saglik.vakifbank.com.tr/medigap/) | 200 | 12,952 | `7defca64b8e5e3af21c09f30976c75c0758e04ee6fc70377006e73f20fdfeedd` | Same-level home comparison. Direct fetch returned 200 with no redirect; browser cache lookup missed. Same generic title/version/help framing as Isbank with noted content differences. |
| [VakifBank outer portal root](https://saglik.vakifbank.com.tr/) | 200 | 4,479 | `4e77f907f8dad404634403aaf64290e203b45ac10db55a734d1d2136bfc7a292` | Separate outer-site context: foundation masthead and links to Medigap/member/pharmacy. Last-Modified: 2021-10-11. |
| [Isbank Facility index](https://medigap.isbank.com.tr/Facility.htm) | 200 | 20,636 | `712a097212434bc473ab043c6c5eb7ff8bb83709059cf4d798e232e4c14f3571` | 23 operations, two support links, revision history. |
| [VakifBank Facility index](https://saglik.vakifbank.com.tr/medigap/Facility.htm) | 200 | 20,636 | `712a097212434bc473ab043c6c5eb7ff8bb83709059cf4d798e232e4c14f3571` | Byte-identical to Isbank Facility index at fetch time. |

The detailed local HTML and per-page response/hash manifest are in `tmp/hf013l-public-source/` (`source-manifest.json`). The per-page ledger below includes both live URLs, status pair, and exact HTML SHA-256. The initial inventory comprises 67 successful HTTP 200 responses: three home/root pages and 32 Facility/index-linked pages per host. Two supplemental exact-link requests were then made: Isbank `/Videos` returned HTTP 200, while the advertised VakifBank guide URL returned HTTP 404 HTML (not a PDF). That guide is a failed source link and its contents are not covered. The browser web cache lookup for the VakifBank Medigap home returned a cache miss; a direct same-host fetch then succeeded without redirect. The manifest therefore has 69 HTTP response records, including the single 404.


## Advertised home-page links checked

The VakifBank Medigap home advertises a guide PDF. Following that exact href, `https://saglik.vakifbank.com.tr/Medigap_Facility_User_Guide.pdf`, returned HTTP 404 at the same URL (1,245-byte HTML error page; SHA-256 `dc1d54dab6ec8c00f70137927504e4f222c8395f10760b6beecfcfa94e08249f`). This is a failed public source link; no guide contents were available, and no alternate path was guessed.

The Isbank Medigap home links to [`/Videos`](https://medigap.isbank.com.tr/Videos), which returned HTTP 200 (10,184 bytes; SHA-256 `df5cf92a1237e7fdb4b974e5204d832da5d3146e2aed47846db1f5378a787a98). Its HTML contains 18 embedded video-source URLs. The table records the titles and URLs from the index; only the `İcmal Oluştur` video has since been visually sampled.

| Video title shown in index | Source URL |
|---|---|
| Hak Sahipliği Sorgulama | [video URL](https://medigap.isbank.com.tr/Content/Videos/001.mp4) |
| Başvuru Ekle | [video URL](https://medigap.isbank.com.tr/Content/Videos/002.mp4) |
| Hizmet Kartı Ekle Ayaktan | [video URL](https://medigap.isbank.com.tr/Content/Videos/005.mp4) |
| Fatura Ekle | [video URL](https://medigap.isbank.com.tr/Content/Videos/007.mp4) |
| Tedavi Raporu Ekle | [video URL](https://medigap.isbank.com.tr/Content/Videos/009.mp4) |
| İcmal Oluştur | [video URL](https://medigap.isbank.com.tr/Content/Videos/008.mp4) |
| Hizmet Kartı Ekle Yatan | [video URL](https://medigap.isbank.com.tr/Content/Videos/006.mp4) |
| Başvuru Ekle Yatan | [video URL](https://medigap.isbank.com.tr/Content/Videos/003.mp4) |
| Başvuru Ekle Yatan İstek | [video URL](https://medigap.isbank.com.tr/Content/Videos/004.mp4) |
| Sağlık Tesisi Yönetimi | [video URL](https://medigap.isbank.com.tr/Content/Videos/017.mp4) |
| Bellek Yenileme | [video URL](https://medigap.isbank.com.tr/Content/Videos/018.mp4) |
| Şifre Değiştirme | [video URL](https://medigap.isbank.com.tr/Content/Videos/016.mp4) |
| Başvuru | [video URL](https://medigap.isbank.com.tr/Content/Videos/010.mp4) |
| Hizmet kartı | [video URL](https://medigap.isbank.com.tr/Content/Videos/011.mp4) |
| Fatura | [video URL](https://medigap.isbank.com.tr/Content/Videos/013.mp4) |
| İcmal | [video URL](https://medigap.isbank.com.tr/Content/Videos/014.mp4) |
| Rapor Sorgula | [video URL](https://medigap.isbank.com.tr/Content/Videos/015.mp4) |
| Doktor Tanım ve Sorgulama | [video URL](https://medigap.isbank.com.tr/Content/Videos/019.mp4) |

**One video sampled:** [`İcmal Oluştur` (008.mp4)](https://medigap.isbank.com.tr/Content/Videos/008.mp4) returned HTTP 200; 4,645,659 bytes; SHA-256 `52e85b8ca1dbe37cbdda2973d66db490b1fe2070c7106f2349539101e8606f23`; Last-Modified `Sat, 05 Sep 2026 20:45:30 GMT`; response content type `audio/mpeg`. Duration is 40.867 seconds and displayed frame size is 1280x720. The local metadata record is `tmp/hf013l-public-source/videos/008.json`; frame samples are under `tmp/hf013l-public-source/videos/frames/`.

Visual samples identify the environment as `Kullanıcı Kabul Ortamı` (user acceptance/test). The UI shows a selected health-facility context, a `Tedavi Grubu Tipi` value of `Yatan Hasta Grubu`, invoice start/end-date filters, invoice-date and facility columns, and a small success toast after save (`İcmal kaydedildi`, Code 1 / operation successful). This is evidence of what the sampled UAT interface shows only. It does not prove production behavior, a 50/100 rule or waiver, nor that the invoice-date filters define the icmal month/cohort or formation-time semantics. No raw invoice values, references, or facility identity are reproduced. The other 17 indexed video files remain unreviewed.

This supplemental link pass covers the two exact hrefs requested, not every asset or public page on either website. The overall public-site source inventory is therefore still bounded; it must not be read as an exhaustive website crawl.

## Facility service operations

Descriptions paraphrase the Facility index. These are published method names and descriptions, not proof of actual accessibility, production behavior, or acceptance for a particular facility.

| Group | Operation | Isbank page | VakifBank page | Index description |
|---|---|---|---|---|
| Session | `StartHealthFacilitySession` | [page](https://medigap.isbank.com.tr/Documents/StartHealthFacilitySession.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/StartHealthFacilitySession.htm) | Creates a facility-service session ticket. |
| Eligibility | `ReadEligibility` | [page](https://medigap.isbank.com.tr/Documents/ReadEligibility.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/ReadEligibility.htm) | Checks the applicant's entitlement. |
| Admission | `AddHealthFacilityAdmission` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityAdmission.htm) | Admits a person whose entitlement has been verified. |
| Admission | `QueryHealthFacilityAdmission` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityAdmission.htm) | Queries a facility admission. |
| Admission | `CancelHealthFacilityAdmission` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityAdmission.htm) | Cancels a facility admission. |
| Service card | `AddHealthFacilityServiceCard` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityServiceCard.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityServiceCard.htm) | Sends services, medicines, and devices for review under applicable procedures. |
| Service card | `QueryHealthFacilityFollowUpService` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityFollowUpService.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityFollowUpService.htm) | Queries a service record. |
| Service card | `CancelHealthFacilityFollowUpService` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityFollowUpService.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityFollowUpService.htm) | Cancels a service record. |
| Invoice | `AddHealthFacilityInvoice` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityInvoice.htm) | Documents a completed treatment for reimbursement. |
| Invoice | `QueryHealthFacilityInvoice` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityInvoice.htm) | Queries an invoice. |
| Invoice | `CancelHealthFacilityInvoice` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityInvoice.htm) | Cancels an invoice. |
| Invoice | `SaveHealthFacilityInvoice` | [page](https://medigap.isbank.com.tr/Documents/SaveHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/SaveHealthFacilityInvoice.htm) | Saves the e-invoice number for an existing invoice. |
| Report | `AddHealthFacilityTreatmentReport` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityTreatmentReport.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityTreatmentReport.htm) | Adds a report prepared during treatment. |
| Report | `QueryHealthFacilityTreatmentReport` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityTreatmentReport.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityTreatmentReport.htm) | Queries a treatment report. |
| Report | `CancelHealthFacilityTreatmentReport` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityTreatmentReport.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityTreatmentReport.htm) | Cancels a treatment report. |
| Print | `PrintHealthFacilityAdmission` | [page](https://medigap.isbank.com.tr/Documents/PrintHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/PrintHealthFacilityAdmission.htm) | Returns admission information as PDF data. |
| Print | `PrintHealthFacilityFollowUpService` | [page](https://medigap.isbank.com.tr/Documents/PrintHealthFacilityFollowUpService.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/PrintHealthFacilityFollowUpService.htm) | Returns service-record information as PDF data. |
| Print | `PrintHealthFacilityInvoice` | [page](https://medigap.isbank.com.tr/Documents/PrintHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/PrintHealthFacilityInvoice.htm) | Returns invoice information as PDF data. |
| Async job | `AddJobHealthFacilityServiceCard` | [page](https://medigap.isbank.com.tr/Documents/AddJobHealthFacilityServiceCard.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddJobHealthFacilityServiceCard.htm) | Creates a service-card job. |
| Async job | `AddJobHealthFacilityInvoice` | [page](https://medigap.isbank.com.tr/Documents/AddJobHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddJobHealthFacilityInvoice.htm) | Creates an invoice-add job. |
| Async job | `QueryHealthFacilityJobServiceCard` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityJobServiceCard.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityJobServiceCard.htm) | Queries a service-card job. |
| Async job | `QueryHealthFacilityJobInvoice` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityJobInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityJobInvoice.htm) | Queries an invoice job. |
| Documents | `CreateDocumentName` | [page](https://medigap.isbank.com.tr/Documents/CreateDocumentName.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CreateDocumentName.htm) | Creates a filename for service/medicine/device material in the documented FTP workflow. |
| Support | `HealthDesk` | [page](https://medigap.isbank.com.tr/Documents/HealthDesk.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthDesk.htm) | Facility reports service-connection questions/issues. |
| Support | `HealthFacilityFAQ` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityFAQ.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityFAQ.htm) | FAQ for sample code, IP changes, timeouts, physician registration, and session errors. |

The index references 25 distinct document pages in this block (23 service-operation pages plus HealthDesk and FAQ); `QueryHealthFacilityInvoice` is linked again in the revision history. Four additional anchors point into the service-card models: `FollowUpDrugRequestModel`, `FollowUpConsultationRequestModel`, `FollowUpHospitalizationRequestModel`, and `HealthFacilitySurgicalOperationRequestModel`. The index also links six shared static tables below. The same list is served on both bank hosts.

## Linked shared tables and type pages

| Linked page | Isbank | VakifBank | Observed structure |
|---|---|---|---|
| Service result codes | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceResultTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceResultTable.htm) | 15 rows including header; code `1` is success; every other code is displayed and processing stops. |
| Specialty/branch codes | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceBranchTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceBranchTable.htm) | 111 rows including header (110 entries). |
| Doctor registration | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityDoctorRegistration.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityDoctorRegistration.htm) | HTTP 200; illustration/image content, no HTML table extracted. |
| Dental service types | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceToothTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceToothTable.htm) | HTTP 200; no machine-readable HTML table found. |
| Bed price list | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceBedPriceListTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceBedPriceListTable.htm) | 4 rows including header (3 entries). |
| Document types | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceDocumentTypeTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceDocumentTypeTable.htm) | 20 rows including header (19 entries). |

The service-card add page embeds model tables for diagnoses, examinations, tests, radiology, other procedures, dental treatment, drugs, devices, consultations, hospitalization, operations, and attached documents. It has 18 tables; its asynchronous job counterpart has 16. The treatment-report add page has three tables. These field/code descriptions are not a complete current service-code catalogue.

## Contract fields and numeric limits

- Session start requires an application ID, facility client token, machine name, request IP, and login model. Other method requests commonly require application ID, session ID, machine name, request IP, and service-request type. Credential/token values are intentionally omitted.
- The FAQ says a facility cannot sign in from an IP other than its registered address. The [session-start contract](https://medigap.isbank.com.tr/Documents/StartHealthFacilitySession.htm) says a changed internet egress IP requires a new facility client token and a mismatched request IP is refused. These are service-connection conditions, not reimbursement rules.
- Admission add requires admission date, patient identifier, provision/branch/follow-up/treatment-group/treatment-type codes, and a document array. Its page explains asynchronous approval: a not-yet-approved admission can return a provision number with `CurrentState = 0`; query it, with `CurrentState = 1` shown for approved. This is API status evidence, separate from PDF portal-stage labels.
- Service-card add requires a follow-up number; service categories and attachments have typed arrays. The method page specifies `ServiceRequestType = ExternalApplications` for that operation.
- Invoice add requires `InvoiceDateTime`, `InvoiceReferenceNumber`, `EpisodeReferenceNumber`, discharge-model array, and document array. `RequestedTotalPrice` is optional. `SaveHealthFacilityInvoice` separately requires an invoice delivery number and e-invoice reference number.
- Treatment-report add requires report number, report date, start date, regulation type, subtype, results, decision, description, diagnoses, physician-registration numbers, and documents; report end date is marked optional.
- Contract fields use types such as `Int32`, `Int64`, `Byte`, `Decimal`, and date/time. These are data types, not published min/max business bounds. No general batch-count min/max appears in the reviewed API method pages.
- The PDF has its own numeric facts: entitlement query up to 10 days back; inpatient admission up to 10 days back and no future admission approval; regular icmal count 50-100 plus a conditional following-month exception. The public Facility contracts do not define the count exception.

The public home/FAQ pages include legacy setup information such as Internet Explorer, .NET Framework 4.5, and outbound port 7123. The service FAQ also gives an approximately one-hour idle/recycle detail explicitly in the test-environment context. The test-only physician registration values in that FAQ are omitted; none of these setup/test facts is promoted as a production business rule.

## Revision-history signals and comparison limits

The shared Facility index lists revision 1.8 on 13 October 2023 for adding an icmal number to invoice-query response. Older entries describe inpatient service-card model support, PDF outputs, multiple documents per service record, follow-up/invoice status fields, and the e-invoice save operation. Both hosts publish the same revision table. This records what the public static docs say, not a live deployment check.

At the same page level, both Medigap homes use the generic Medigap facility-portal title and version framing. The foundation masthead is on the VakifBank outer root, not its `/medigap/` home. **Unverified:** the page-level content differences do not establish contracting entity, payer UUID, currency, facility eligibility, bank-specific operational rules, or current service availability. Identical static API documentation alone cannot prove the two banks have identical business rules.

The PDF's 50-100 icmal baseline must not be described as a verified bank-global count rule based only on this API index. The bounded finding is: no icmal create/list operation appears in the public Facility index or the static method pages linked from it; invoice query exposes an icmal number. No API method was called and no live behavior was tested.

## Per-page static source ledger

Hashes below are for local HTML response bytes. Each page pair had identical hashes. The manifest stores both complete URLs, statuses, response metadata, and local paths.

| Static page | Isbank URL | VakifBank URL | HTTP (Isbank/Vakif) | SHA-256 |
|---|---|---|---:|---|
| `Facility.htm` | [page](https://medigap.isbank.com.tr/Facility.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Facility.htm) | 200 / 200 | `712a097212434bc473ab043c6c5eb7ff8bb83709059cf4d798e232e4c14f3571` |
| `StartHealthFacilitySession.htm` | [page](https://medigap.isbank.com.tr/Documents/StartHealthFacilitySession.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/StartHealthFacilitySession.htm) | 200 / 200 | `5e0626cd11f46543f27371034886022d694569ab5c2b264fe78e9101f1147d54` |
| `ReadEligibility.htm` | [page](https://medigap.isbank.com.tr/Documents/ReadEligibility.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/ReadEligibility.htm) | 200 / 200 | `9445603b9ea2604b5f333fe0463c8cb802e422b84f5a6bf19278061dce45c0e2` |
| `AddHealthFacilityAdmission.htm` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityAdmission.htm) | 200 / 200 | `aea53ae52310071e5f98d66fc6b793247c77cb2b112faf6d32db63fa85a8ba3a` |
| `QueryHealthFacilityAdmission.htm` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityAdmission.htm) | 200 / 200 | `d76c9acf511e0d9eaf402086df801ff120fdcdc42eb6a78568a3f653c08027f4` |
| `CancelHealthFacilityAdmission.htm` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityAdmission.htm) | 200 / 200 | `d4ac9c7a65452777a02b8b20fa866060b807c776fb7222bfb96a05c315fba63f` |
| `AddHealthFacilityServiceCard.htm` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityServiceCard.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityServiceCard.htm) | 200 / 200 | `4c844dafb28023e07dfb860b94cf01892cb2888925b75d124713a8784d207545` |
| `QueryHealthFacilityFollowUpService.htm` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityFollowUpService.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityFollowUpService.htm) | 200 / 200 | `048f0164ec2620ac7cf1d67cc377ef1927a4575e3bfeb1c1ff2828e324a8e3a5` |
| `CancelHealthFacilityFollowUpService.htm` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityFollowUpService.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityFollowUpService.htm) | 200 / 200 | `3be87429dd595980e271a0211525190a9adcacad429f9023069563d8d75f1e49` |
| `AddHealthFacilityInvoice.htm` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityInvoice.htm) | 200 / 200 | `12595dc29c236145aee6f86d214df8f42d584dae288f393b08ebacb913cdf503` |
| `QueryHealthFacilityInvoice.htm` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityInvoice.htm) | 200 / 200 | `a1fe1cac47e0d3bcc096c6a36abc758bd8c28915010081eb8179adb81b77bc85` |
| `CancelHealthFacilityInvoice.htm` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityInvoice.htm) | 200 / 200 | `11017ec01982567dd5d14c5e04294b2cd90315274b6b17f261005400460fd46e` |
| `AddHealthFacilityTreatmentReport.htm` | [page](https://medigap.isbank.com.tr/Documents/AddHealthFacilityTreatmentReport.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddHealthFacilityTreatmentReport.htm) | 200 / 200 | `bc5e6fd4fcf5b846322de938b58f1b7186ca045352f94eddbd7cbfa9b2aa900d` |
| `QueryHealthFacilityTreatmentReport.htm` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityTreatmentReport.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityTreatmentReport.htm) | 200 / 200 | `3c420316febd17df3c05ba162623ac70d0ff4c9818be20c8f5476460e9a43dcb` |
| `CancelHealthFacilityTreatmentReport.htm` | [page](https://medigap.isbank.com.tr/Documents/CancelHealthFacilityTreatmentReport.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CancelHealthFacilityTreatmentReport.htm) | 200 / 200 | `f32907b6be81c9b57fc6ebcebc0387732b36b11b102981ca496cdb1212715954` |
| `PrintHealthFacilityAdmission.htm` | [page](https://medigap.isbank.com.tr/Documents/PrintHealthFacilityAdmission.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/PrintHealthFacilityAdmission.htm) | 200 / 200 | `f70deb3ac97249a59f5f9ad29625b9436153ded7cd1eabe9195d7062a07b36fa` |
| `PrintHealthFacilityFollowUpService.htm` | [page](https://medigap.isbank.com.tr/Documents/PrintHealthFacilityFollowUpService.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/PrintHealthFacilityFollowUpService.htm) | 200 / 200 | `dc93226dda50782ef18b271a606711e738f91b1392b209c699cdc838f8a14a27` |
| `PrintHealthFacilityInvoice.htm` | [page](https://medigap.isbank.com.tr/Documents/PrintHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/PrintHealthFacilityInvoice.htm) | 200 / 200 | `8acf4fcd57b1bfffff2419238074424c387a0444e02e640d0b287e524d472ed0` |
| `AddJobHealthFacilityServiceCard.htm` | [page](https://medigap.isbank.com.tr/Documents/AddJobHealthFacilityServiceCard.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddJobHealthFacilityServiceCard.htm) | 200 / 200 | `a6af196c0d43e50f3063285f30954a259a28782af8f43a2240cc3cd4c4e8bb9e` |
| `AddJobHealthFacilityInvoice.htm` | [page](https://medigap.isbank.com.tr/Documents/AddJobHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/AddJobHealthFacilityInvoice.htm) | 200 / 200 | `453a36c3ae3948a234e6df4b3877439c89cc8513f9b49577014f688427729cd9` |
| `QueryHealthFacilityJobServiceCard.htm` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityJobServiceCard.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityJobServiceCard.htm) | 200 / 200 | `42644efb772f7f2b86fab2be7254e7853e093b860c9a576c03224a4b2ee750a9` |
| `QueryHealthFacilityJobInvoice.htm` | [page](https://medigap.isbank.com.tr/Documents/QueryHealthFacilityJobInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/QueryHealthFacilityJobInvoice.htm) | 200 / 200 | `d9e629edf1a8c0a245d0dfcf6d09b57fb8947e2eda7259b8ab2f98bcd1d19764` |
| `CreateDocumentName.htm` | [page](https://medigap.isbank.com.tr/Documents/CreateDocumentName.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/CreateDocumentName.htm) | 200 / 200 | `9463e5d22bdea4b3a98d1159f602725a57d24662595e62fabef9d4406372c9f9` |
| `HealthDesk.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthDesk.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthDesk.htm) | 200 / 200 | `f2f218135a82ffa1500f3c5f1454d8d503fd33927b5ef6e8a2bf4cc4012b8367` |
| `HealthFacilityFAQ.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityFAQ.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityFAQ.htm) | 200 / 200 | `4ade4f67503eaef0562391ea14becdb4492fb4d04b3a11430d21bcb28e893b32` |
| `SaveHealthFacilityInvoice.htm` | [page](https://medigap.isbank.com.tr/Documents/SaveHealthFacilityInvoice.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/SaveHealthFacilityInvoice.htm) | 200 / 200 | `d3cc4e2c02a04395496307233e536f09c6c02c02e6641fbd038518a14ad22e03` |
| `HealthFacilityServiceResultTable.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceResultTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceResultTable.htm) | 200 / 200 | `5d65d6520a46b4ecb10b6ab4323e2779fccb3914d98777582b810934492d0089` |
| `HealthFacilityServiceBranchTable.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceBranchTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceBranchTable.htm) | 200 / 200 | `19e3494a2448d499ddfc9c5ed1fca68fc94ab75a59abc955b28fb6be5cecca32` |
| `HealthFacilityDoctorRegistration.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityDoctorRegistration.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityDoctorRegistration.htm) | 200 / 200 | `54896cc254b2bdbecefd9f5189f66b996fe7ae130f1a9562df3823e02985af97` |
| `HealthFacilityServiceToothTable.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceToothTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceToothTable.htm) | 200 / 200 | `fa3165e59fca2b6abcd5c327bf317e79513a8ee748069f366cce87927a77fe78` |
| `HealthFacilityServiceBedPriceListTable.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceBedPriceListTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceBedPriceListTable.htm) | 200 / 200 | `ee268ee9b9ea91d95c07da72711fb50856413e43539ba05a4b8f88362d9c66c0` |
| `HealthFacilityServiceDocumentTypeTable.htm` | [page](https://medigap.isbank.com.tr/Documents/HealthFacilityServiceDocumentTypeTable.htm) | [page](https://saglik.vakifbank.com.tr/medigap/Documents/HealthFacilityServiceDocumentTypeTable.htm) | 200 / 200 | `adb089f211042b5113c78eec6dceecc1207448bb7d88c428f2fb17096dd91867` |

The initial paired crawl contains 67 HTML responses (three home/root pages and 32 pages per host). The two supplemental home-link fetches bring `source-manifest.json` to 69 HTML response records, including the VakifBank guide 404. Separately, one video (008.mp4) has its own metadata record and was visually sampled; the other 17 video binaries were not fetched. Binary sample archives, the WSDL/service endpoint, external helpdesk content, and authenticated/live service behavior remain outside this bounded audit.
