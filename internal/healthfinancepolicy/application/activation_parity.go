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

// ActivationBillingRow carries the exact nullable scalar projected by the existing
// billing loader, plus raw JSON used only for internal safety classification.
type ActivationBillingRow struct {
	RawSetting
	Scalar *string
}

var activationBillingKeys = []domain.Key{
	domain.AllocationTolerance, domain.BatchDecisionThreshold, domain.BatchMaxInvoices,
	domain.BatchMinInvoices, domain.InvoiceRequiresImage,
	domain.ReimbursementDuplicateWindowDays, domain.SettlementCheckerThreshold,
}

const maxActivationProofCases = 100000
const maxScheduleValidationWork = 5000000

// ProveInvoiceActivation checks the entire admitted civil-date and payer domain.
// Rows and raw JSON stay in memory; only safe normalized values leave this function.
func ProveInvoiceActivation(tenant uuid.UUID, in ActivationPreviewInput, schedule domain.Schedule, rows []ActivationBillingRow) (ActivationPreview, error) {
	out := ActivationPreview{ActivationTuple: in.ActivationTuple, CheckedScheduleRevisionID: schedule.RevisionID, Blockers: []string{}}
	if !in.Valid() || tenant == uuid.Nil || schedule.TenantID != tenant || schedule.RevisionID != in.ExpectedHeadID {
		return out, ErrInvalid
	}
	byKey := make(map[domain.Key]ActivationBillingRow, len(rows))
	raw := make(map[string]string, len(rows))
	inventoryRows := make([]RawSetting, 0, len(rows))
	for _, row := range rows {
		key := domain.Key(row.Key)
		if row.TenantID != tenant || !isActivationBillingKey(key) || byKey[key].TenantID != uuid.Nil {
			return out, ErrInvalid
		}
		byKey[key] = row
		inventoryRows = append(inventoryRows, row.RawSetting)
		if !row.IsSensitive && row.Scalar != nil {
			raw[row.Key] = *row.Scalar
		}
	}
	entries, err := Inventory(tenant, in.CheckingCurrency, inventoryRows)
	if err != nil {
		return out, err
	}
	byInventory := map[domain.Key]InventoryEntry{}
	for _, e := range entries {
		byInventory[e.Key] = e
	}
	selected := byInventory[in.FieldKey]
	out.LegacySource = ActivationSource{Status: selected.Status, NormalizedValue: selected.Normalized, RowVersion: selected.RowVersion, CreatedAt: selected.CreatedAt, UpdatedAt: selected.UpdatedAt}
	groupBlocked := false
	for _, key := range activationBillingKeys {
		row, exists := byKey[key]
		if exists && (row.IsSensitive || row.Scalar == nil) {
			groupBlocked = true
		}
	}
	if groupBlocked {
		out.Blockers = append(out.Blockers, "legacy_group_unreadable")
	}
	if selected.Blocker {
		out.Blockers = append(out.Blockers, "legacy_source_unprovable")
	}
	actual := settings.FromMap(raw)
	switch in.FieldKey {
	case domain.AllocationTolerance:
		f, _ := domain.Lookup(in.FieldKey)
		v, e := domain.ParseValue(f, actual.AllocationTolerance, in.CheckingCurrency)
		if e != nil {
			out.Blockers = append(out.Blockers, "legacy_source_unprovable")
		} else {
			out.LegacyValue = v.String()
		}
	case domain.InvoiceRequiresImage:
		out.LegacyValue = strconv.FormatBool(actual.InvoiceRequiresImage)
	}
	if selected.Blocker || groupBlocked {
		out.LegacyValue = ""
	}
	boundaries := map[string]bool{"0001-01-01": true}
	payers := map[uuid.UUID]bool{uuid.Nil: true}
	for _, rec := range schedule.Records {
		if rec.Key != in.FieldKey || in.FieldKey == domain.AllocationTolerance && rec.Currency != in.CurrencySelector {
			continue
		}
		boundaries[rec.From] = true
		if rec.To != "" {
			boundaries[rec.To] = true
		}
		if rec.Scope == domain.Payer {
			payers[rec.PayerID] = true
		}
	}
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
	validationWork := len(schedule.Records)*len(schedule.Records) + 2*(len(allBoundaries)+1)*len(allPayers)*len(schedule.Records)
	days := make([]string, 0, len(boundaries))
	for day := range boundaries {
		days = append(days, day)
	}
	sort.Strings(days)
	ids := make([]uuid.UUID, 0, len(payers))
	for id := range payers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	out.CoverageDatePartitions, out.CoveragePayerContexts = len(days), len(ids)
	if len(schedule.Records) > 1000 || validationWork > maxScheduleValidationWork || len(days) == 0 || len(days)*len(ids) > maxActivationProofCases {
		out.Blockers = append(out.Blockers, "coverage_too_complex")
	} else {
		validated, validationErr := domain.ValidateSchedule(schedule)
		if validationErr != nil {
			out.Blockers = append(out.Blockers, "schedule_invalid")
		}
		if validationErr == nil && out.LegacyValue != "" {
			for _, day := range days {
				for _, payer := range ids {
					decisions, e := validated.Resolve(domain.Context{TenantID: tenant, BusinessDate: day, Currency: in.CheckingCurrency, PayerID: payer}, in.FieldKey)
					if e != nil {
						out.Blockers = append(out.Blockers, "schedule_invalid")
						break
					}
					if decisions[0].Value.String() != out.LegacyValue {
						out.Blockers = append(out.Blockers, "value_mismatch")
						break
					}
				}
				if len(out.Blockers) > 0 {
					break
				}
			}
		}
	}
	if len(out.Blockers) == 0 {
		out.Ready = true
		out.ReviewFingerprint = activationReviewFingerprint(tenant, in, out.LegacyValue, selected, byKey, byInventory)
	}
	return out, nil
}

func isActivationBillingKey(k domain.Key) bool {
	for _, key := range activationBillingKeys {
		if key == k {
			return true
		}
	}
	return false
}

func activationReviewFingerprint(tenant uuid.UUID, in ActivationPreviewInput, value string, selected InventoryEntry, rows map[domain.Key]ActivationBillingRow, classified map[domain.Key]InventoryEntry) string {
	type source struct {
		Key                  domain.Key
		Status               InventoryStatus
		RowVersion           int64
		CreatedAt, UpdatedAt string
	}
	sources := make([]source, 0, len(activationBillingKeys))
	for _, key := range activationBillingKeys {
		r, exists := rows[key]
		status := classified[key].Status
		if !exists {
			status = Absent
		}
		s := source{Key: key, Status: status}
		if exists {
			s.RowVersion, s.CreatedAt, s.UpdatedAt = r.RowVersion, r.CreatedAt.UTC().Format(time.RFC3339Nano), r.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		sources = append(sources, s)
	}
	body, _ := json.Marshal(struct {
		Tenant                     uuid.UUID
		Field                      domain.Key
		Selector, CheckingCurrency string
		Schedule                   uuid.UUID
		Version, Value             string
		SelectedStatus             InventoryStatus
		Sources                    []source
	}{tenant, in.FieldKey, in.CurrencySelector, in.CheckingCurrency, in.ExpectedHeadID, ActivationValidatorVersion, value, selected.Status, sources})
	hash := sha256.Sum256(body)
	return hex.EncodeToString(hash[:])
}
