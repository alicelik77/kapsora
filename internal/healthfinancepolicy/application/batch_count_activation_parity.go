package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/settings"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

// ProveBatchCountActivation covers every count-key interval and payer context.
// The supplied rows are the nullable projection of all seven billing settings.
func ProveBatchCountActivation(tenant uuid.UUID, in BatchCountActivationPreviewInput, schedule domain.Schedule, rows []ActivationBillingRow) (BatchCountActivationPreview, error) {
	out := BatchCountActivationPreview{CheckedScheduleRevisionID: schedule.RevisionID, Blockers: []string{}, ValidatorVersion: BatchCountActivationValidatorVersion}
	if tenant == uuid.Nil || in.ExpectedHeadID == uuid.Nil || schedule.TenantID != tenant || schedule.RevisionID != in.ExpectedHeadID {
		return out, ErrInvalid
	}
	byKey := map[domain.Key]ActivationBillingRow{}
	raw := map[string]string{}
	counts := []RawSetting{}
	groupUnreadable := false
	for _, row := range rows {
		key := domain.Key(row.Key)
		if row.TenantID != tenant || !isActivationBillingKey(key) {
			return out, ErrInvalid
		}
		if _, exists := byKey[key]; exists {
			return out, ErrInvalid
		}
		byKey[key] = row
		if row.IsSensitive || row.Scalar == nil {
			groupUnreadable = true
		} else {
			raw[row.Key] = *row.Scalar
		}
		if key == domain.BatchMinInvoices || key == domain.BatchMaxInvoices {
			counts = append(counts, row.RawSetting)
		}
	}
	entries, err := InventoryBatchCounts(tenant, counts)
	if err != nil {
		return out, err
	}
	actual := settings.FromMap(raw)
	for _, entry := range entries {
		source := ActivationSource{Status: entry.Status, NormalizedValue: entry.Normalized, RowVersion: entry.RowVersion, CreatedAt: entry.CreatedAt, UpdatedAt: entry.UpdatedAt}
		var got int
		if entry.Key == domain.BatchMinInvoices {
			out.MinimumSource = source
			got = actual.BatchMinInvoices
		} else {
			out.MaximumSource = source
			got = actual.BatchMaxInvoices
		}
		if entry.Blocker || !entry.Parity || entry.Status != Absent && entry.Status != ValidLegacy || entry.Normalized != strconv.Itoa(got) {
			out.Blockers = appendUniqueBlocker(out.Blockers, "legacy_source_unprovable")
		} else if entry.Key == domain.BatchMinInvoices {
			n := got
			out.LegacyMinimum = &n
		} else {
			n := got
			out.LegacyMaximum = &n
		}
	}
	if groupUnreadable {
		out.Blockers = appendUniqueBlocker(out.Blockers, "legacy_group_unreadable")
		out.LegacyMinimum, out.LegacyMaximum = nil, nil
	}
	boundaries := map[string]bool{"0001-01-01": true}
	payers := map[uuid.UUID]bool{uuid.Nil: true}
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
		if rec.Key == domain.BatchMinInvoices || rec.Key == domain.BatchMaxInvoices {
			boundaries[rec.From] = true
			if rec.To != "" {
				boundaries[rec.To] = true
			}
			if rec.Scope == domain.Payer {
				payers[rec.PayerID] = true
			}
		}
	}
	days := make([]string, 0, len(boundaries))
	for day := range boundaries {
		days = append(days, day)
	}
	sort.Strings(days)
	ids := make([]uuid.UUID, 0, len(payers))
	for payer := range payers {
		ids = append(ids, payer)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	out.CoverageDatePartitions, out.CoveragePayerContexts = len(days), len(ids)
	work := len(schedule.Records)*len(schedule.Records) + 2*(len(allBoundaries)+1)*len(allPayers)*len(schedule.Records)
	if len(schedule.Records) > 1000 || work > maxScheduleValidationWork || len(days)*len(ids) > maxActivationProofCases {
		out.Blockers = appendUniqueBlocker(out.Blockers, "coverage_too_complex")
		return out, nil
	}
	validated, err := domain.ValidateSchedule(schedule)
	if err != nil {
		out.Blockers = appendUniqueBlocker(out.Blockers, "schedule_invalid")
		return out, nil
	}
	if out.LegacyMinimum == nil || out.LegacyMaximum == nil {
		return out, nil
	}
	for _, day := range days {
		for _, payer := range ids {
			decisions, e := validated.Resolve(domain.Context{TenantID: tenant, BusinessDate: day, PayerID: payer}, domain.BatchMinInvoices, domain.BatchMaxInvoices)
			if e != nil || len(decisions) != 2 {
				out.Blockers = appendUniqueBlocker(out.Blockers, "schedule_invalid")
				return out, nil
			}
			if decisions[0].Value.Integer != *out.LegacyMinimum || decisions[1].Value.Integer != *out.LegacyMaximum {
				out.Blockers = appendUniqueBlocker(out.Blockers, "value_mismatch")
				return out, nil
			}
		}
	}
	if len(out.Blockers) == 0 {
		out.Ready, out.CountPredicateParityProven = true, true
		out.ReviewFingerprint = batchCountReviewFingerprint(tenant, in, out, byKey)
	}
	return out, nil
}

func appendUniqueBlocker(blockers []string, code string) []string {
	for _, b := range blockers {
		if b == code {
			return blockers
		}
	}
	return append(blockers, code)
}

func batchCountReviewFingerprint(tenant uuid.UUID, in BatchCountActivationPreviewInput, out BatchCountActivationPreview, rows map[domain.Key]ActivationBillingRow) string {
	type source struct {
		Key                  domain.Key
		Present              bool
		Status               string
		Version              int64
		CreatedAt, UpdatedAt string
	}
	sources := make([]source, 0, len(activationBillingKeys))
	for _, key := range activationBillingKeys {
		r, exists := rows[key]
		s := source{Key: key, Present: exists, Status: string(Absent)}
		if exists {
			s.Status = "scalar"
			if r.IsSensitive {
				s.Status = "sensitive"
			} else if _, shape := scalarShape(r.ValueJSON); shape == "null" || shape == "invalid" {
				s.Status = shape
			} else if shape == "unsupported" {
				s.Status = shape
			}
			s.Version, s.CreatedAt, s.UpdatedAt = r.RowVersion, r.CreatedAt.UTC().Format(time.RFC3339Nano), r.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		sources = append(sources, s)
	}
	body, _ := json.Marshal(struct {
		Tenant, Head                 uuid.UUID
		Validator                    string
		Minimum, Maximum             int
		MinimumStatus, MaximumStatus InventoryStatus
		Sources                      []source
	}{
		tenant, in.ExpectedHeadID, BatchCountActivationValidatorVersion, *out.LegacyMinimum, *out.LegacyMaximum, out.MinimumSource.Status, out.MaximumSource.Status, sources,
	})
	hash := sha256.Sum256(body)
	return hex.EncodeToString(hash[:])
}
