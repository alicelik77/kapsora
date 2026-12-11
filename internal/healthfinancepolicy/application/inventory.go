package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	benefit "github.com/celikbros/kapsora/internal/benefit/domain"
	"github.com/celikbros/kapsora/internal/billing/settings"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
)

type InventoryStatus string

const (
	Absent                    InventoryStatus = "absent"
	ValidLegacy               InventoryStatus = "valid_legacy"
	InvalidValue              InventoryStatus = "invalid_value"
	UnsupportedRepresentation InventoryStatus = "unsupported_representation"
)

// RawSetting is restricted to the rows and metadata returned by the read-only adapter.
type RawSetting struct {
	TenantID    uuid.UUID
	Key         string
	ValueJSON   []byte
	IsSensitive bool
	RowVersion  int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// InventoryEntry never contains raw JSON. Sensitive and malformed values are redacted.
// No policy version is invented for a legacy setting.
type InventoryEntry struct {
	Key          domain.Key
	Currency     string
	Status       InventoryStatus
	Origin       string
	Redacted     bool
	Normalized   string
	LegacyResult string
	Parity       bool
	Blocker      bool
	RowVersion   int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Inventory validates every known field against the old consumer's representation and
// compares its normalized typed value with the actual current consumer result. The caller
// supplies the command currency; no tenant currency is guessed from an old JSON row.
func Inventory(tenantID uuid.UUID, currency string, rows []RawSetting) ([]InventoryEntry, error) {
	return inventorySelected(tenantID, currency, rows, domain.Registry(), true)
}

// InventoryHealthWindows classifies only the admission-window group. It never
// needs or invents a currency, and uses the same scalar and legacy parser as Inventory.
func InventoryHealthWindows(tenantID uuid.UUID, rows []RawSetting) ([]InventoryEntry, error) {
	backdate, _ := domain.Lookup(domain.BackdateDays)
	future, _ := domain.Lookup(domain.FutureDays)
	return inventorySelected(tenantID, "", rows, []domain.Field{backdate, future}, false)
}

// InventoryBatchCounts classifies the two currency-independent batch size fields.
// The caller must pass only count rows; other billing rows are inspected separately
// for group-level loader failures.
func InventoryBatchCounts(tenantID uuid.UUID, rows []RawSetting) ([]InventoryEntry, error) {
	minimum, _ := domain.Lookup(domain.BatchMinInvoices)
	maximum, _ := domain.Lookup(domain.BatchMaxInvoices)
	return inventorySelected(tenantID, "", rows, []domain.Field{minimum, maximum}, false)
}

// InventoryFinanceField classifies one observed finance field. Integer days need no
// currency; money fields require the command's currency. Other settings are not inferred.
func InventoryFinanceField(tenantID uuid.UUID, key domain.Key, currency string, rows []RawSetting) (InventoryEntry, error) {
	if key != domain.BatchDecisionThreshold && key != domain.SettlementCheckerThreshold &&
		key != domain.ReimbursementDuplicateWindowDays {
		return InventoryEntry{}, fmt.Errorf("inventory: unsupported finance key")
	}
	field, _ := domain.Lookup(key)
	entries, err := inventorySelected(tenantID, currency, rows, []domain.Field{field}, field.Kind == domain.Money)
	if err != nil {
		return InventoryEntry{}, err
	}
	return entries[0], nil
}

func inventorySelected(tenantID uuid.UUID, currency string, rows []RawSetting, fields []domain.Field, requireCurrency bool) ([]InventoryEntry, error) {
	if tenantID == uuid.Nil {
		return nil, fmt.Errorf("inventory: tenant required")
	}
	if f, ok := domain.Lookup(domain.AllocationTolerance); ok && requireCurrency {
		if _, err := domain.ParseValue(f, f.Default, currency); err != nil {
			return nil, fmt.Errorf("inventory: currency required")
		}
	}
	byKey := make(map[domain.Key]RawSetting, len(rows))
	for _, row := range rows {
		if row.TenantID != tenantID {
			return nil, fmt.Errorf("inventory: tenant mismatch")
		}
		key := domain.Key(row.Key)
		allowed := false
		for _, f := range fields {
			allowed = allowed || f.Key == key
		}
		if !allowed {
			return nil, fmt.Errorf("inventory: unsupported key")
		}
		if _, exists := byKey[key]; exists {
			return nil, fmt.Errorf("inventory: duplicate key")
		}
		byKey[key] = row
	}
	legacyRaw := map[string]string{}
	for key, row := range byKey {
		if row.IsSensitive {
			continue
		}
		s, ok := scalar(row.ValueJSON)
		if ok {
			legacyRaw[string(key)] = s
		}
	}
	legacyBilling := settings.FromMap(legacyRaw)
	out := make([]InventoryEntry, 0, len(fields))
	for _, f := range fields {
		row, exists := byKey[f.Key]
		e := InventoryEntry{Key: f.Key, Status: Absent, Origin: "application_default"}
		if f.Kind == domain.Money {
			e.Currency = currency
		}
		if !exists {
			v, err := domain.ParseValue(f, f.Default, currency)
			if err != nil {
				return nil, err
			}
			e.Normalized, e.LegacyResult, e.Parity = v.String(), v.String(), true
			out = append(out, e)
			continue
		}
		e.Origin, e.RowVersion, e.CreatedAt, e.UpdatedAt = "legacy_setting", row.RowVersion, row.CreatedAt, row.UpdatedAt
		e.Redacted = row.IsSensitive
		if row.IsSensitive {
			e.Status, e.Blocker = UnsupportedRepresentation, true
			out = append(out, e)
			continue
		}
		raw, shape := scalarShape(row.ValueJSON)
		if shape != "null" && shape != "invalid" {
			e.LegacyResult = legacyResult(f.Key, legacyBilling, legacyRaw)
		}
		if shape == "unsupported" {
			e.Status = UnsupportedRepresentation
			e.Redacted = true
			e.Blocker = true
			out = append(out, e)
			continue
		}
		if shape == "invalid" || shape == "null" {
			e.Status = InvalidValue
			e.Redacted = true
			e.Blocker = true
			out = append(out, e)
			continue
		}
		value, ok := legacyValue(f, raw, currency)
		if !ok {
			e.Status = InvalidValue
			e.Redacted = true
			e.Blocker = true
			out = append(out, e)
			continue
		}
		e.Status = ValidLegacy
		e.Normalized = value.String()
		e.Parity = value.String() == e.LegacyResult
		e.Blocker = !e.Parity
		out = append(out, e)
	}
	// A hidden member makes comparison of the inherited pair unknowable. Any
	// impossible configured pair also blocks both entries, including a defaulted one.
	minRow, minExists := byKey[domain.BatchMinInvoices]
	maxRow, maxExists := byKey[domain.BatchMaxInvoices]
	unknownPair := minExists && minRow.IsSensitive || maxExists && maxRow.IsSensitive
	var min, max *InventoryEntry
	for i := range out {
		switch out[i].Key {
		case domain.BatchMinInvoices:
			min = &out[i]
		case domain.BatchMaxInvoices:
			max = &out[i]
		}
	}
	if min != nil && max != nil {
		lo, loErr := strconv.Atoi(min.Normalized)
		hi, hiErr := strconv.Atoi(max.Normalized)
		if unknownPair || min.Blocker || max.Blocker || loErr != nil || hiErr != nil || lo > hi {
			min.Parity, max.Parity = false, false
			min.Blocker, max.Blocker = true, true
			if unknownPair {
				min.LegacyResult, max.LegacyResult = "", ""
			}
		}
	}
	// The current billing loader scans all its keys in one query; SQL JSON null makes
	// that scan fail. A hidden value also prevents a truthful group comparison.
	// Health reads both window settings before making the admission decision.
	billingUnknown, healthUnknown := false, false
	for key, row := range byKey {
		shape := ""
		if !row.IsSensitive {
			_, shape = scalarShape(row.ValueJSON)
		}
		if row.IsSensitive || shape == "null" {
			if strings.HasPrefix(string(key), "billing.") {
				billingUnknown = true
			} else {
				healthUnknown = true
			}
		}
	}
	for i := range out {
		if billingUnknown && strings.HasPrefix(string(out[i].Key), "billing.") || healthUnknown && strings.HasPrefix(string(out[i].Key), "health.") {
			out[i].LegacyResult, out[i].Parity, out[i].Blocker = "", false, true
		}
	}
	return out, nil
}

func scalar(raw []byte) (string, bool) { s, shape := scalarShape(raw); return s, shape == "scalar" }

func scalarShape(raw []byte) (string, string) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", "invalid"
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return "", "invalid"
	}
	switch x := v.(type) {
	case nil:
		return "", "null"
	case string:
		return x, "scalar"
	case bool:
		return strconv.FormatBool(x), "scalar"
	case json.Number:
		return string(x), "scalar"
	case map[string]any, []any:
		return "", "unsupported"
	default:
		return "", "invalid"
	}
}

func legacyValue(f domain.Field, raw, currency string) (domain.Value, bool) {
	var normalized string
	switch f.Kind {
	case domain.Integer:
		if f.Key == domain.BackdateDays || f.Key == domain.FutureDays {
			if raw == "" {
				return domain.Value{}, false
			}
			for _, c := range raw {
				if c < '0' || c > '9' {
					return domain.Value{}, false
				}
			}
			normalized = raw
		} else {
			n, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil {
				return domain.Value{}, false
			}
			normalized = strconv.Itoa(n)
		}
	case domain.Boolean:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return domain.Value{}, false
		}
		normalized = strconv.FormatBool(b)
	case domain.Money:
		var q benefit.Quantity
		var err error
		if f.Key == domain.AllocationTolerance {
			q, err = benefit.ParseQuantity(raw)
		} else {
			q, err = benefit.ParseQuantity(strings.TrimSpace(raw))
		}
		if err != nil {
			return domain.Value{}, false
		}
		normalized = q.String()
	}
	v, err := domain.ParseValue(f, normalized, currency)
	return v, err == nil
}

func legacyResult(key domain.Key, b settings.Values, raw map[string]string) string {
	switch key {
	case domain.BackdateDays, domain.FutureDays:
		f, _ := domain.Lookup(key)
		v, ok := legacyValue(f, raw[string(key)], "")
		if ok {
			return v.String()
		}
		return f.Default
	case domain.AllocationTolerance:
		return b.AllocationTolerance
	case domain.InvoiceRequiresImage:
		return strconv.FormatBool(b.InvoiceRequiresImage)
	case domain.BatchMinInvoices:
		return strconv.Itoa(b.BatchMinInvoices)
	case domain.BatchMaxInvoices:
		return strconv.Itoa(b.BatchMaxInvoices)
	case domain.BatchDecisionThreshold:
		return b.BatchDecisionThreshold
	case domain.SettlementCheckerThreshold:
		return b.SettlementCheckerThreshold
	case domain.ReimbursementDuplicateWindowDays:
		return strconv.Itoa(b.ReimbursementWindowDays)
	default:
		return ""
	}
}
