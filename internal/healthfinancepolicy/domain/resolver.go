package domain

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
)

var ErrConfiguration = errors.New("healthfinancepolicy: invalid configuration")

// Context is a caller-supplied, already validated business context, never an authority grant.
// BusinessDate is a civil YYYY-MM-DD day; callers convert timestamps in the tenant zone.
type Context struct {
	TenantID     uuid.UUID
	PayerID      uuid.UUID
	BusinessDate string
	Currency     string
}

// Record is immutable supplied content within one supplied schedule revision. The first
// registry intentionally admits no program, contract, service or category selector.
type Record struct {
	TenantID         uuid.UUID
	ContentVersionID uuid.UUID
	Key              Key
	Scope            Scope
	PayerID          uuid.UUID
	ServiceID        uuid.UUID
	CategoryPath     string
	Currency         string
	Value            string
	From             string
	To               string
}

type Schedule struct {
	TenantID   uuid.UUID
	RevisionID uuid.UUID
	Records    []Record
}

type Provenance struct {
	Scope              Scope
	Origin             string
	ScheduleRevisionID uuid.UUID
	ContentVersionID   uuid.UUID
	BusinessDate       string
	TenantID           uuid.UUID
	PayerID            uuid.UUID
	Currency           string
	EffectiveFrom      string
	EffectiveTo        string
}

type Decision struct {
	Key        Key
	Value      Value
	Provenance Provenance
}

func civil(raw string) (time.Time, error) {
	if len(raw) != len("2006-01-02") {
		return time.Time{}, fmt.Errorf("invalid civil date")
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil || d.Year() < 1 || d.Format("2006-01-02") != raw {
		return time.Time{}, fmt.Errorf("invalid civil date")
	}
	return d, nil
}

func validateRecord(s Schedule, r Record) error {
	f, ok := Lookup(r.Key)
	if !ok {
		return fmt.Errorf("%w: unsupported key", ErrConfiguration)
	}
	if s.TenantID == uuid.Nil || s.RevisionID == uuid.Nil || r.TenantID != s.TenantID || r.ContentVersionID == uuid.Nil {
		return fmt.Errorf("%w: missing or foreign identity", ErrConfiguration)
	}
	if r.ServiceID != uuid.Nil || r.CategoryPath != "" {
		return fmt.Errorf("%w: unsupported service selector", ErrConfiguration)
	}
	allowed := false
	for _, scope := range f.Scopes {
		if r.Scope == scope {
			allowed = true
		}
	}
	if !allowed {
		return fmt.Errorf("%w: unsupported scope", ErrConfiguration)
	}
	if r.Scope == Payer && r.PayerID == uuid.Nil || r.Scope == Tenant && r.PayerID != uuid.Nil {
		return fmt.Errorf("%w: malformed scope", ErrConfiguration)
	}
	from, err := civil(r.From)
	if err != nil {
		return fmt.Errorf("%w: from date", ErrConfiguration)
	}
	if r.To != "" {
		to, err := civil(r.To)
		if err != nil || !from.Before(to) {
			return fmt.Errorf("%w: interval", ErrConfiguration)
		}
	}
	if f.Kind != Money && r.Currency != "" {
		return fmt.Errorf("%w: unexpected currency", ErrConfiguration)
	}
	if _, err := ParseValue(f, r.Value, r.Currency); err != nil {
		return fmt.Errorf("%w: %s", ErrConfiguration, err.Error())
	}
	return nil
}

func (s Schedule) Validate() error {
	if s.TenantID == uuid.Nil || s.RevisionID == uuid.Nil {
		return fmt.Errorf("%w: missing schedule identity", ErrConfiguration)
	}
	for _, r := range s.Records {
		if err := validateRecord(s, r); err != nil {
			return err
		}
	}
	content := map[uuid.UUID]Record{}
	for _, r := range s.Records {
		if prior, ok := content[r.ContentVersionID]; ok {
			if prior.Key != r.Key || prior.Scope != r.Scope || prior.PayerID != r.PayerID || prior.Currency != r.Currency || prior.Value != r.Value {
				return fmt.Errorf("%w: conflicting content version", ErrConfiguration)
			}
		} else {
			content[r.ContentVersionID] = r
		}
	}
	// One revision has at most one applicable interval for each exact selector.
	for i, a := range s.Records {
		for _, b := range s.Records[i+1:] {
			if a.Key != b.Key || a.Scope != b.Scope || a.PayerID != b.PayerID || a.Currency != b.Currency {
				continue
			}
			if (a.To == "" || b.From < a.To) && (b.To == "" || a.From < b.To) {
				return fmt.Errorf("%w: overlapping candidates", ErrConfiguration)
			}
		}
	}
	return validateDependent(s)
}

func (s Schedule) resolveOne(c Context, key Key) (Decision, error) {
	f, ok := Lookup(key)
	if !ok {
		return Decision{}, fmt.Errorf("%w: unsupported key", ErrConfiguration)
	}
	if c.TenantID == uuid.Nil || c.TenantID != s.TenantID {
		return Decision{}, fmt.Errorf("%w: tenant mismatch", ErrConfiguration)
	}
	day, err := civil(c.BusinessDate)
	if err != nil {
		return Decision{}, fmt.Errorf("%w: business date", ErrConfiguration)
	}
	if f.Kind == Money && !currencyCode.MatchString(c.Currency) {
		return Decision{}, fmt.Errorf("%w: currency", ErrConfiguration)
	}
	if f.Kind != Money && c.Currency != "" && !currencyCode.MatchString(c.Currency) {
		return Decision{}, fmt.Errorf("%w: currency", ErrConfiguration)
	}
	var chosen *Record
	for i := range s.Records {
		r := &s.Records[i]
		if r.Key != key || r.Scope == Payer && r.PayerID != c.PayerID || f.Kind == Money && r.Currency != c.Currency {
			continue
		}
		from, _ := civil(r.From)
		if day.Before(from) {
			continue
		}
		if r.To != "" {
			to, _ := civil(r.To)
			if !day.Before(to) {
				continue
			}
		}
		if chosen == nil || r.Scope == Payer && chosen.Scope == Tenant {
			chosen = r
		} else if r.Scope == chosen.Scope {
			return Decision{}, fmt.Errorf("%w: tied candidates", ErrConfiguration)
		}
	}
	if chosen == nil {
		v, err := ParseValue(f, f.Default, c.Currency)
		if err != nil {
			return Decision{}, fmt.Errorf("%w: default: %s", ErrConfiguration, err.Error())
		}
		return Decision{key, v, Provenance{Scope: Default, Origin: "application_default", ScheduleRevisionID: s.RevisionID, BusinessDate: c.BusinessDate, TenantID: c.TenantID, PayerID: c.PayerID, Currency: v.Currency}}, nil
	}
	v, err := ParseValue(f, chosen.Value, chosen.Currency)
	if err != nil {
		return Decision{}, fmt.Errorf("%w: %s", ErrConfiguration, err.Error())
	}
	return Decision{key, v, Provenance{Scope: chosen.Scope, Origin: "configured", ScheduleRevisionID: s.RevisionID, ContentVersionID: chosen.ContentVersionID, BusinessDate: c.BusinessDate, TenantID: c.TenantID, PayerID: c.PayerID, Currency: v.Currency, EffectiveFrom: chosen.From, EffectiveTo: chosen.To}}, nil
}

// Resolve returns only requested fields. The batch count pair is checked together after
// inheritance even if the caller requested just one of its members.
func (s Schedule) Resolve(c Context, keys ...Key) ([]Decision, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return s.resolveValidated(c, keys...)
}

// ValidatedSchedule freezes a fully checked schedule for repeated civil-boundary
// resolution. Construction performs the complete schedule validation once.
type ValidatedSchedule struct{ schedule Schedule }

func ValidateSchedule(s Schedule) (ValidatedSchedule, error) {
	copyOf := s
	copyOf.Records = append([]Record(nil), s.Records...)
	if err := copyOf.Validate(); err != nil {
		return ValidatedSchedule{}, err
	}
	return ValidatedSchedule{schedule: copyOf}, nil
}

func (v ValidatedSchedule) Resolve(c Context, keys ...Key) ([]Decision, error) {
	if v.schedule.RevisionID == uuid.Nil {
		return nil, ErrConfiguration
	}
	return v.schedule.resolveValidated(c, keys...)
}

func (s Schedule) resolveValidated(c Context, keys ...Key) ([]Decision, error) {
	out := make([]Decision, 0, len(keys))
	checkPair := false
	for _, key := range keys {
		d, err := s.resolveOne(c, key)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
		if key == BatchMinInvoices || key == BatchMaxInvoices {
			checkPair = true
		}
	}
	if checkPair {
		lo, err := s.resolveOne(c, BatchMinInvoices)
		if err != nil {
			return nil, err
		}
		hi, err := s.resolveOne(c, BatchMaxInvoices)
		if err != nil {
			return nil, err
		}
		if lo.Value.Integer > hi.Value.Integer {
			return nil, fmt.Errorf("%w: batch minimum exceeds maximum", ErrConfiguration)
		}
	}
	return out, nil
}

func validateDependent(s Schedule) error {
	// Check every boundary and one day before the earliest boundary. Between boundaries
	// the selected content cannot change. Include every configured payer and currency.
	days := map[string]bool{}
	payers := map[uuid.UUID]bool{uuid.Nil: true}
	for _, r := range s.Records {
		days[r.From] = true
		if r.To != "" {
			days[r.To] = true
		}
		if r.Scope == Payer {
			payers[r.PayerID] = true
		}
	}
	if len(days) == 0 {
		return nil
	}
	ordered := make([]string, 0, len(days))
	for d := range days {
		ordered = append(ordered, d)
	}
	sort.Strings(ordered)
	first, _ := civil(ordered[0])
	if previous := first.AddDate(0, 0, -1); previous.Year() >= 1 {
		days[previous.Format("2006-01-02")] = true
	}
	for d := range days {
		for payer := range payers {
			c := Context{TenantID: s.TenantID, PayerID: payer, BusinessDate: d}
			lo, err := s.resolveOne(c, BatchMinInvoices)
			if err != nil {
				return err
			}
			hi, err := s.resolveOne(c, BatchMaxInvoices)
			if err != nil {
				return err
			}
			if lo.Value.Integer > hi.Value.Integer {
				return fmt.Errorf("%w: batch minimum exceeds maximum", ErrConfiguration)
			}
		}
	}
	return nil
}
