package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/pricing"
)

var ErrDeviceBarcodeUnknown = errors.New("claim: device barcode not mapped to service")
var ErrSurgeryReferenceUnknown = errors.New("claim: surgery reference outside provider or inactive")
var ErrCriterionUnknown = errors.New("claim: surgery criterion not active in code system")

// DeviceItem names an opaque barcode through a tenant catalogue edition. Catalogue IDs
// and a contract price are resolved by the server, never accepted from this input.
type DeviceItem struct {
	Barcode           string
	CodeSystemCode    string
	CodeSystemVersion string
	CatalogItemID     *uuid.UUID
	CodeSystemID      *uuid.UUID
	MappingID         *uuid.UUID
	PriceSource       *string
}

type SurgeryItem struct {
	OperatorPractitionerID               uuid.UUID
	AnesthetistPractitionerID            *uuid.UUID
	OperatingRoomServiceDefinitionID     *uuid.UUID
	SpecialCircumstanceCodeSystemID      *uuid.UUID
	SpecialCircumstanceCodeSystemVersion *string
	SpecialCircumstanceCodes             []string
}

type LineSpecialtyValidator interface {
	ResolveDeviceBarcode(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, time.Time, DeviceItem) (DeviceItem, error)
	ValidateSurgery(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, time.Time, SurgeryItem) (SurgeryItem, error)
}

func checkSpecialtyShape(lines []NewLineInput) error {
	for i, line := range lines {
		path := fmt.Sprintf("lines[%d]", i)
		if line.DeviceItem != nil && line.Surgery != nil {
			return fieldError(path, "EXCLUSIVE", "cihaz ve cerrahi aynı satırda olamaz")
		}
		if d := line.DeviceItem; d != nil {
			if len(d.Barcode) < 1 || len(d.Barcode) > 64 || strings.TrimSpace(d.Barcode) != d.Barcode ||
				len(d.CodeSystemCode) < 1 || len(d.CodeSystemCode) > 40 ||
				len(d.CodeSystemVersion) < 1 || len(d.CodeSystemVersion) > 32 {
				return fieldError(path+".deviceItem", "FORMAT", "barkod ve kod sistemi geçersiz")
			}
		}
		if surgery := line.Surgery; surgery != nil {
			if surgery.OperatorPractitionerID == uuid.Nil || len(surgery.SpecialCircumstanceCodes) > 16 {
				return fieldError(path+".surgery", "INVALID", "cerrahi bilgisi geçersiz")
			}
			if len(surgery.SpecialCircumstanceCodes) > 0 && surgery.SpecialCircumstanceCodeSystemID == nil {
				return fieldError(path+".surgery.specialCircumstanceCodeSystemId", "REQUIRED", "kod sistemi gerekli")
			}
			seen := map[string]bool{}
			for _, code := range surgery.SpecialCircumstanceCodes {
				if len(code) < 1 || len(code) > 64 || strings.TrimSpace(code) != code || seen[code] {
					return fieldError(path+".surgery.specialCircumstanceCodes", "FORMAT", "ölçüt kodu geçersiz veya yinelenmiş")
				}
				seen[code] = true
			}
		}
	}
	return nil
}

func containsSpecialty(lines []NewLineInput) bool {
	for _, line := range lines {
		if line.DeviceItem != nil || line.Surgery != nil {
			return true
		}
	}
	return false
}

func (s *Service) resolveLineSpecialties(ctx context.Context, tx pgx.Tx, tenantID, providerID uuid.UUID,
	serviceDate time.Time, lines []NewLineInput,
) error {
	validator, _ := s.repo.(LineSpecialtyValidator)
	for i := range lines {
		if lines[i].DeviceItem != nil {
			if validator == nil {
				return fieldError(fmt.Sprintf("lines[%d].deviceItem", i), "UNAVAILABLE", "cihaz kataloğu kullanılamıyor")
			}
			resolved, err := validator.ResolveDeviceBarcode(ctx, tx, tenantID, lines[i].ServiceDefinitionID, serviceDate, *lines[i].DeviceItem)
			if err != nil {
				if errors.Is(err, ErrDeviceBarcodeUnknown) {
					return fieldError(fmt.Sprintf("lines[%d].deviceItem", i), "NOT_FOUND", "barkod hizmet eşlemesi bulunamadı")
				}
				return err
			}
			lines[i].DeviceItem = &resolved
		}
		if lines[i].Surgery != nil {
			if validator == nil {
				return fieldError(fmt.Sprintf("lines[%d].surgery", i), "UNAVAILABLE", "cerrahi kataloğu kullanılamıyor")
			}
			resolved, err := validator.ValidateSurgery(ctx, tx, tenantID, providerID, serviceDate, *lines[i].Surgery)
			if err != nil {
				if errors.Is(err, ErrSurgeryReferenceUnknown) {
					return fieldError(fmt.Sprintf("lines[%d].surgery", i), "NOT_FOUND", "cerrahi referansı kullanılamıyor")
				}
				if errors.Is(err, ErrCriterionUnknown) {
					return fieldError(fmt.Sprintf("lines[%d].surgery.specialCircumstanceCodes", i), "NOT_FOUND", "ölçüt kodu geçerli değil")
				}
				return err
			}
			lines[i].Surgery = &resolved
		}
	}
	return nil
}

func surgeryCriteria(line LineRecord) []string {
	if line.Surgery == nil || line.Surgery.SpecialCircumstanceCodeSystemID == nil || line.Surgery.SpecialCircumstanceCodeSystemVersion == nil {
		return []string{}
	}
	out := make([]string, 0, len(line.Surgery.SpecialCircumstanceCodes))
	for _, code := range line.Surgery.SpecialCircumstanceCodes {
		out = append(out, pricing.SurgicalCriterionRuleCode(*line.Surgery.SpecialCircumstanceCodeSystemID,
			*line.Surgery.SpecialCircumstanceCodeSystemVersion, code))
	}
	return out
}

// validateStoredSpecialties repeats catalogue and provider checks at submit time. A draft
// may outlive its mapping, practitioner assignment, or service date; its earlier lookup
// cannot authorize the later immutable claim.
func (s *Service) validateStoredSpecialties(ctx context.Context, tx pgx.Tx, tenantID, providerID uuid.UUID,
	serviceDate time.Time, lines []LineRecord) error {
	validator, _ := s.repo.(LineSpecialtyValidator)
	for _, line := range lines {
		if line.DeviceItem == nil && line.Surgery == nil {
			continue
		}
		if validator == nil {
			return fieldError("lines", "UNAVAILABLE", "özel satır doğrulaması kullanılamıyor")
		}
		if line.DeviceItem != nil {
			resolved, err := validator.ResolveDeviceBarcode(ctx, tx, tenantID, line.ServiceDefinitionID, serviceDate, *line.DeviceItem)
			if err != nil || resolved.CatalogItemID == nil || line.DeviceItem.CatalogItemID == nil ||
				*resolved.CatalogItemID != *line.DeviceItem.CatalogItemID || resolved.MappingID == nil ||
				line.DeviceItem.MappingID == nil || *resolved.MappingID != *line.DeviceItem.MappingID {
				if err != nil && !errors.Is(err, ErrDeviceBarcodeUnknown) {
					return err
				}
				return fieldError("lines.deviceItem", "STALE_MAPPING", "barkod hizmet eşlemesi artık geçerli değil")
			}
		}
		if line.Surgery != nil {
			_, err := validator.ValidateSurgery(ctx, tx, tenantID, providerID, serviceDate, *line.Surgery)
			if err != nil {
				if errors.Is(err, ErrSurgeryReferenceUnknown) || errors.Is(err, ErrCriterionUnknown) {
					return fieldError("lines.surgery", "STALE_REFERENCE", "cerrahi referans artık geçerli değil")
				}
				return err
			}
		}
	}
	return nil
}
