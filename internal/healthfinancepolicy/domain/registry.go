// Package domain defines the first, deliberately bounded health and finance policy contract.
// Resolution is a pure calculation. A supplied context is not an authorization proof.
package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	benefit "github.com/celikbros/kapsora/internal/benefit/domain"
)

type Key string
type Kind string
type Scope string

const (
	Integer Kind  = "integer"
	Boolean Kind  = "boolean"
	Money   Kind  = "money"
	Tenant  Scope = "tenant"
	Payer   Scope = "payer"
	Default Scope = "default"

	BackdateDays                      Key = "health.inpatient.backdate_days"
	FutureDays                        Key = "health.inpatient.future_days"
	AllocationTolerance               Key = "billing.allocation_tolerance"
	InvoiceRequiresImage              Key = "billing.invoice_requires_image"
	BatchMinInvoices                  Key = "billing.batch_min_invoices"
	BatchMaxInvoices                  Key = "billing.batch_max_invoices"
	BatchDecisionThreshold            Key = "billing.batch_decision_threshold"
	SettlementCheckerThreshold        Key = "billing.settlement_checker_threshold"
	ReimbursementDuplicateWindowDays  Key = "billing.reimbursement_duplicate_window_days"
	EligibilityHistoricalLookbackDays Key = "eligibility.historical_lookback_days"
)

// Field is immutable registry metadata. Money defaults and limits are exact decimal text.
// CurrencyBasis names the currency supplied by the validated command context.
type Field struct {
	Key           Key
	Kind          Kind
	Scopes        []Scope
	Consumer      string
	DateBasis     string
	CurrencyBasis string
	Default       string
	Minimum       string
	Maximum       string
}

var fields = []Field{
	{BackdateDays, Integer, []Scope{Payer, Tenant}, "admission", "admission_date", "", "3", "0", "3650"},
	{FutureDays, Integer, []Scope{Payer, Tenant}, "admission", "admission_date", "", "30", "0", "3650"},
	{AllocationTolerance, Money, []Scope{Payer, Tenant}, "invoice", "invoice_date", "invoice_currency", "0.01", "0", "1000"},
	{InvoiceRequiresImage, Boolean, []Scope{Payer, Tenant}, "invoice", "invoice_date", "", "true", "", ""},
	{BatchMinInvoices, Integer, []Scope{Payer, Tenant}, "batch", "batch_period_start", "", "1", "1", "5000"},
	{BatchMaxInvoices, Integer, []Scope{Payer, Tenant}, "batch", "batch_period_start", "", "500", "1", "5000"},
	{BatchDecisionThreshold, Money, []Scope{Payer, Tenant}, "batch", "command_local_date", "batch_currency", "100000", "0", "100000000000"},
	{SettlementCheckerThreshold, Money, []Scope{Tenant}, "settlement", "command_local_date", "settlement_currency", "50000", "0", "100000000000"},
	{ReimbursementDuplicateWindowDays, Integer, []Scope{Tenant}, "reimbursement", "command_local_date", "", "180", "1", "1825"},
	{EligibilityHistoricalLookbackDays, Integer, []Scope{Payer, Tenant}, "eligibility", "service_date", "", "0", "0", "3650"},
}

func Registry() []Field {
	out := make([]Field, len(fields))
	for i, f := range fields {
		out[i] = f
		out[i].Scopes = append([]Scope(nil), f.Scopes...)
	}
	return out
}

func Lookup(key Key) (Field, bool) {
	for _, f := range fields {
		if f.Key == key {
			f.Scopes = append([]Scope(nil), f.Scopes...)
			return f, true
		}
	}
	return Field{}, false
}

// Value is a validated typed value. Only the member matching Kind is meaningful.
type Value struct {
	Kind     Kind
	Integer  int
	Boolean  bool
	Decimal  benefit.Quantity
	Currency string
}

func (v Value) String() string {
	switch v.Kind {
	case Integer:
		return strconv.Itoa(v.Integer)
	case Boolean:
		return strconv.FormatBool(v.Boolean)
	case Money:
		return v.Decimal.String()
	default:
		return ""
	}
}

var wholeNumber = regexp.MustCompile(`^[0-9]+$`)
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// ParseValue validates the strict typed contract. Whole numbers are unsigned decimal digits.
func ParseValue(f Field, raw, currency string) (Value, error) {
	v := Value{Kind: f.Kind}
	switch f.Kind {
	case Integer:
		if !wholeNumber.MatchString(raw) {
			return Value{}, fmt.Errorf("%s: invalid whole number", f.Key)
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return Value{}, fmt.Errorf("%s: invalid whole number", f.Key)
		}
		lo, _ := strconv.Atoi(f.Minimum)
		hi, _ := strconv.Atoi(f.Maximum)
		if n < lo || n > hi {
			return Value{}, fmt.Errorf("%s: outside bounds", f.Key)
		}
		v.Integer = n
	case Boolean:
		if raw != "true" && raw != "false" {
			return Value{}, fmt.Errorf("%s: invalid boolean", f.Key)
		}
		v.Boolean = raw == "true"
	case Money:
		if !currencyCode.MatchString(currency) {
			return Value{}, fmt.Errorf("%s: invalid currency", f.Key)
		}
		q, err := benefit.ParseQuantity(raw)
		if err != nil || strings.TrimSpace(raw) != raw || q.IsNegative() {
			return Value{}, fmt.Errorf("%s: invalid decimal", f.Key)
		}
		min := benefit.MustQuantity(f.Minimum)
		max := benefit.MustQuantity(f.Maximum)
		if q.Cmp(min) < 0 || q.Cmp(max) > 0 {
			return Value{}, fmt.Errorf("%s: outside bounds", f.Key)
		}
		v.Decimal, v.Currency = q, currency
	default:
		return Value{}, fmt.Errorf("%s: unsupported type", f.Key)
	}
	return v, nil
}
