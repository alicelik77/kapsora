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

// ProveFinanceActivation checks the selected field across every effective-date
// boundary and payer context while retaining the billing loader's seven-row shape.
func ProveFinanceActivation(tenant uuid.UUID, in FinanceActivationPreviewInput, schedule domain.Schedule, rows []ActivationBillingRow) (FinanceActivationPreview, error) {
	out := FinanceActivationPreview{FinanceActivationTuple: in.FinanceActivationTuple, CheckedScheduleRevisionID: schedule.RevisionID, Blockers: []string{}, ValidatorVersion: FinanceActivationValidatorVersion}
	if tenant == uuid.Nil || !in.Valid() || in.ExpectedHeadID == uuid.Nil || schedule.TenantID != tenant || schedule.RevisionID != in.ExpectedHeadID {
		return out, ErrInvalid
	}
	byKey := map[domain.Key]ActivationBillingRow{}
	raw := map[string]string{}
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
	}
	if groupUnreadable {
		out.Blockers = appendUniqueBlocker(out.Blockers, "legacy_group_unreadable")
	}
	field, _ := domain.Lookup(in.FieldKey)
	var selectedRows []RawSetting
	if row, exists := byKey[in.FieldKey]; exists {
		selectedRows = []RawSetting{row.RawSetting}
	}
	entries, err := inventorySelected(tenant, in.CurrencySelector, selectedRows, []domain.Field{field}, field.Kind == domain.Money)
	if err != nil {
		return out, err
	}
	selected := entries[0]
	out.LegacySource = ActivationSource{Status: selected.Status, NormalizedValue: selected.Normalized, RowVersion: selected.RowVersion, CreatedAt: selected.CreatedAt, UpdatedAt: selected.UpdatedAt}
	actual := settings.FromMap(raw)
	switch in.FieldKey {
	case domain.BatchDecisionThreshold:
		out.LegacyValue = actual.BatchDecisionThreshold
	case domain.SettlementCheckerThreshold:
		out.LegacyValue = actual.SettlementCheckerThreshold
	case domain.ReimbursementDuplicateWindowDays:
		out.LegacyValue = strconv.Itoa(actual.ReimbursementWindowDays)
	}
	if selected.Blocker || !selected.Parity || selected.Normalized != out.LegacyValue || selected.Status != Absent && selected.Status != ValidLegacy {
		out.Blockers = appendUniqueBlocker(out.Blockers, "legacy_source_unprovable")
	}
	if groupUnreadable || selected.Blocker {
		out.LegacyValue = ""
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
		if rec.Key != in.FieldKey || field.Kind == domain.Money && rec.Currency != in.CurrencySelector {
			continue
		}
		boundaries[rec.From] = true
		if rec.To != "" {
			boundaries[rec.To] = true
		}
		if in.FieldKey == domain.BatchDecisionThreshold && rec.Scope == domain.Payer {
			payers[rec.PayerID] = true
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
	if out.LegacyValue == "" {
		return out, nil
	}
	for _, day := range days {
		for _, payer := range ids {
			decisions, e := validated.Resolve(domain.Context{TenantID: tenant, BusinessDate: day, PayerID: payer, Currency: in.CurrencySelector}, in.FieldKey)
			if e != nil || len(decisions) != 1 {
				out.Blockers = appendUniqueBlocker(out.Blockers, "schedule_invalid")
				return out, nil
			}
			if decisions[0].Value.String() != out.LegacyValue {
				out.Blockers = appendUniqueBlocker(out.Blockers, "value_mismatch")
				return out, nil
			}
		}
	}
	if len(out.Blockers) == 0 {
		out.Ready = true
		out.ReviewFingerprint = financeReviewFingerprint(tenant, in, out, byKey)
	}
	return out, nil
}

func financeReviewFingerprint(tenant uuid.UUID, in FinanceActivationPreviewInput, out FinanceActivationPreview, rows map[domain.Key]ActivationBillingRow) string {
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
			} else if _, shape := scalarShape(r.ValueJSON); shape != "scalar" {
				s.Status = shape
			}
			s.Version, s.CreatedAt, s.UpdatedAt = r.RowVersion, r.CreatedAt.UTC().Format(time.RFC3339Nano), r.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		sources = append(sources, s)
	}
	body, _ := json.Marshal(struct {
		Tenant           uuid.UUID
		Field            domain.Key
		Selector         string
		Head             uuid.UUID
		Validator, Value string
		SelectedStatus   InventoryStatus
		Sources          []source
	}{
		tenant, in.FieldKey, in.CurrencySelector, in.ExpectedHeadID, FinanceActivationValidatorVersion, out.LegacyValue, out.LegacySource.Status, sources,
	})
	hash := sha256.Sum256(body)
	return hex.EncodeToString(hash[:])
}
