package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

type AdmissionActivationRow struct {
	RawSetting
	Scalar *string
}

// ProveAdmissionActivation establishes numeric parity for both windows over every
// civil-date partition. It makes no claim about UTC versus tenant-day outcomes.
func ProveAdmissionActivation(tenant uuid.UUID, in AdmissionActivationPreviewInput, zone string, schedule domain.Schedule, rows []AdmissionActivationRow) (AdmissionActivationPreview, error) {
	out := AdmissionActivationPreview{CheckedScheduleRevisionID: schedule.RevisionID, Blockers: []string{}, LegacyDateBasis: AdmissionLegacyDateBasis, DateBasis: AdmissionDateBasis, TenantZone: zone}
	if tenant == uuid.Nil || in.ExpectedHeadID == uuid.Nil || schedule.TenantID != tenant || schedule.RevisionID != in.ExpectedHeadID {
		return out, ErrInvalid
	}
	if !AdmissionZoneSupported(zone) {
		out.Blockers = append(out.Blockers, "zone_invalid")
		out.TenantZone = ""
	}
	for _, rec := range schedule.Records {
		if (rec.Key == domain.BackdateDays || rec.Key == domain.FutureDays) && rec.Scope == domain.Payer {
			out.Blockers = append(out.Blockers, "payer_admission_requires_separate_activation")
			break
		}
	}
	rawRows := make([]RawSetting, 0, len(rows))
	byKey := map[domain.Key]AdmissionActivationRow{}
	for _, row := range rows {
		rawRows = append(rawRows, row.RawSetting)
		byKey[domain.Key(row.Key)] = row
	}
	entries, e := InventoryHealthWindows(tenant, rawRows)
	if e != nil {
		return out, e
	}
	for i, entry := range entries {
		if row, exists := byKey[entry.Key]; exists && !row.IsSensitive && entry.Status == ValidLegacy {
			field, _ := domain.Lookup(entry.Key)
			if row.Scalar == nil {
				out.Blockers = append(out.Blockers, "legacy_source_unprovable")
			} else if actual, ok := legacyValue(field, *row.Scalar, ""); !ok || actual.String() != entry.Normalized {
				out.Blockers = append(out.Blockers, "legacy_source_unprovable")
			}
		}
		source := ActivationSource{Status: entry.Status, NormalizedValue: entry.Normalized, RowVersion: entry.RowVersion, CreatedAt: entry.CreatedAt, UpdatedAt: entry.UpdatedAt}
		if i == 0 {
			out.BackdateSource = source
		} else {
			out.FutureSource = source
		}
		if entry.Blocker || !entry.Parity || (entry.Status != Absent && entry.Status != ValidLegacy) {
			out.Blockers = append(out.Blockers, "legacy_source_unprovable")
		}
		if !entry.Blocker && entry.Parity {
			n, err := strconv.Atoi(entry.Normalized)
			if err != nil {
				out.Blockers = append(out.Blockers, "legacy_source_unprovable")
			} else if i == 0 {
				out.LegacyBackdateDays = &n
			} else {
				out.LegacyFutureDays = &n
			}
		}
	}
	if len(entries) != 2 {
		return out, ErrInvalid
	}
	boundaries := map[string]bool{"0001-01-01": true}
	for _, rec := range schedule.Records {
		if rec.Key == domain.BackdateDays || rec.Key == domain.FutureDays {
			boundaries[rec.From] = true
			if rec.To != "" {
				boundaries[rec.To] = true
			}
		}
	}
	days := make([]string, 0, len(boundaries))
	for day := range boundaries {
		days = append(days, day)
	}
	sort.Strings(days)
	out.CoverageDatePartitions = len(days)
	allBoundaries := map[string]bool{}
	allPayers := map[uuid.UUID]bool{uuid.Nil: true}
	for _, rec := range schedule.Records {
		allBoundaries[rec.From] = true
		if rec.To != "" {
			allBoundaries[rec.To] = true
		}
		if rec.Scope == domain.Payer {
			allPayers[rec.PayerID] = true
		}
	}
	work := len(schedule.Records)*len(schedule.Records) + 2*(len(allBoundaries)+1)*len(allPayers)*len(schedule.Records)
	if len(schedule.Records) > 1000 || work > maxScheduleValidationWork || len(days) > maxActivationProofCases {
		out.Blockers = append(out.Blockers, "coverage_too_complex")
		return out, nil
	}
	validated, e := domain.ValidateSchedule(schedule)
	if e != nil {
		out.Blockers = append(out.Blockers, "schedule_invalid")
		return out, nil
	}
	if out.LegacyBackdateDays == nil || out.LegacyFutureDays == nil {
		return out, nil
	}
	for _, day := range days {
		decisions, err := validated.Resolve(domain.Context{TenantID: tenant, BusinessDate: day}, domain.BackdateDays, domain.FutureDays)
		if err != nil || len(decisions) != 2 {
			out.Blockers = append(out.Blockers, "schedule_invalid")
			break
		}
		if decisions[0].Value.Integer != *out.LegacyBackdateDays || decisions[1].Value.Integer != *out.LegacyFutureDays {
			out.Blockers = append(out.Blockers, "value_mismatch")
			break
		}
	}
	if len(out.Blockers) == 0 {
		out.NumericParityProven = true
		out.Ready = true
		out.ReviewFingerprint = admissionReviewFingerprint(tenant, in, zone, out)
	}
	return out, nil
}

func admissionReviewFingerprint(tenant uuid.UUID, in AdmissionActivationPreviewInput, zone string, out AdmissionActivationPreview) string {
	type source struct {
		Status    InventoryStatus
		Value     string
		Version   int64
		CreatedAt string
		UpdatedAt string
	}
	pack := func(s ActivationSource) source {
		v := source{Status: s.Status, Value: s.NormalizedValue}
		if s.Status == ValidLegacy {
			v.Version = s.RowVersion
			v.CreatedAt = s.CreatedAt.UTC().Format(time.RFC3339Nano)
			v.UpdatedAt = s.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		return v
	}
	data, _ := json.Marshal(struct {
		Tenant                                   uuid.UUID
		Head                                     uuid.UUID
		Validator, LegacyBasis, Basis, Ack, Zone string
		Backdate, Future                         source
	}{
		tenant, in.ExpectedHeadID, AdmissionActivationValidatorVersion, AdmissionLegacyDateBasis, AdmissionDateBasis, AdmissionDateTransitionAck, zone, pack(out.BackdateSource), pack(out.FutureSource),
	})
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
