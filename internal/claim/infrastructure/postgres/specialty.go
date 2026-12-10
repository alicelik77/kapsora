package claimpg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/claim/application"
)

var _ application.LineSpecialtyValidator = Repository{}

func (Repository) ResolveDeviceBarcode(ctx context.Context, tx pgx.Tx, tenantID, serviceID uuid.UUID,
	serviceDate time.Time, in application.DeviceItem,
) (application.DeviceItem, error) {
	rows, err := tx.Query(ctx, `SELECT cs.id,cv.id,m.id FROM catalog.code_system cs
      JOIN catalog.code_value cv ON cv.tenant_id=cs.tenant_id AND cv.code_system_id=cs.id
      JOIN catalog.service_code_mapping m ON m.tenant_id=cs.tenant_id AND m.code_system_id=cs.id AND m.code=cv.code
      JOIN catalog.service_definition d ON d.tenant_id=m.tenant_id AND d.id=m.service_definition_id
      WHERE cs.tenant_id=$1 AND cs.code=$2 AND cs.version=$3 AND cs.status='ACTIVE'
        AND cs.valid_from<=$4::date AND (cs.valid_to IS NULL OR cs.valid_to>$4::date)
        AND cv.code=$5 AND cv.active AND cv.valid_from<=$4::date AND (cv.valid_to IS NULL OR cv.valid_to>$4::date)
        AND m.service_definition_id=$6 AND m.valid_from<=$4::date AND (m.valid_to IS NULL OR m.valid_to>$4::date)
        AND d.active LIMIT 2`, tenantID, in.CodeSystemCode, in.CodeSystemVersion, serviceDate, in.Barcode, serviceID)
	if err != nil {
		return in, fmt.Errorf("claim: resolve device barcode: %w", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var systemID, valueID, mappingID uuid.UUID
		if err := rows.Scan(&systemID, &valueID, &mappingID); err != nil {
			return in, err
		}
		in.CodeSystemID = &systemID
		in.CatalogItemID = &valueID
		in.MappingID = &mappingID
		n++
	}
	if err := rows.Err(); err != nil {
		return in, err
	}
	if n != 1 {
		return in, application.ErrDeviceBarcodeUnknown
	}
	return in, nil
}

func practitionerUsable(ctx context.Context, tx pgx.Tx, tenantID, providerOrgID, practitionerID uuid.UUID,
	serviceDate time.Time,
) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM provider.practitioner p
      JOIN provider.provider_profile pf ON pf.tenant_id=p.tenant_id AND pf.id=p.provider_profile_id
      WHERE p.tenant_id=$1 AND pf.tenant_organization_id=$2 AND p.id=$3 AND p.status='ACTIVE'
        AND (p.valid_from IS NULL OR p.valid_from<=$4::date)
        AND (p.valid_to IS NULL OR p.valid_to>$4::date))`, tenantID, providerOrgID, practitionerID, serviceDate).Scan(&found)
	return found, err
}

func (Repository) ValidateSurgery(ctx context.Context, tx pgx.Tx, tenantID, providerOrgID uuid.UUID,
	serviceDate time.Time, in application.SurgeryItem,
) (application.SurgeryItem, error) {
	found, err := practitionerUsable(ctx, tx, tenantID, providerOrgID, in.OperatorPractitionerID, serviceDate)
	if err != nil {
		return in, err
	}
	if !found {
		return in, application.ErrSurgeryReferenceUnknown
	}
	if in.AnesthetistPractitionerID != nil {
		found, err = practitionerUsable(ctx, tx, tenantID, providerOrgID, *in.AnesthetistPractitionerID, serviceDate)
		if err != nil {
			return in, err
		}
		if !found {
			return in, application.ErrSurgeryReferenceUnknown
		}
	}
	if in.OperatingRoomServiceDefinitionID != nil {
		var active bool
		err = tx.QueryRow(ctx, `SELECT d.active AND c.active AND c.domain_code='HEALTH'
          FROM catalog.service_definition d JOIN catalog.service_category c
          ON c.tenant_id=d.tenant_id AND c.id=d.category_id
          WHERE d.tenant_id=$1 AND d.id=$2`, tenantID, *in.OperatingRoomServiceDefinitionID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) || !active {
			return in, application.ErrSurgeryReferenceUnknown
		}
		if err != nil {
			return in, err
		}
	}
	if in.SpecialCircumstanceCodeSystemID != nil {
		var version string
		err = tx.QueryRow(ctx, `SELECT version FROM catalog.code_system WHERE tenant_id=$1 AND id=$2
          AND status='ACTIVE' AND valid_from<=$3::date AND (valid_to IS NULL OR valid_to>$3::date)`,
			tenantID, *in.SpecialCircumstanceCodeSystemID, serviceDate).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return in, application.ErrCriterionUnknown
		}
		if err != nil {
			return in, err
		}
		in.SpecialCircumstanceCodeSystemVersion = &version
		for _, code := range in.SpecialCircumstanceCodes {
			var active bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM catalog.code_value WHERE tenant_id=$1
              AND code_system_id=$2 AND code=$3 AND active AND valid_from<=$4::date
              AND (valid_to IS NULL OR valid_to>$4::date))`, tenantID, *in.SpecialCircumstanceCodeSystemID, code, serviceDate).Scan(&active)
			if err != nil {
				return in, err
			}
			if !active {
				return in, application.ErrCriterionUnknown
			}
		}
	}
	return in, nil
}

func saveClaimLineSpecialty(ctx context.Context, tx pgx.Tx, tenantID, versionID uuid.UUID, lineNo int,
	device *application.DeviceItem, surgery *application.SurgeryItem,
) error {
	if device == nil && surgery == nil {
		return nil
	}
	var kind string
	var barcode *string
	var systemCode, systemVersion, criterionVersion *string
	var systemID, valueID, mappingID, operatorID, anesthetistID, roomID, criterionID *uuid.UUID
	codes := []string{}
	if device != nil {
		kind = "DEVICE"
		barcode = &device.Barcode
		systemCode = &device.CodeSystemCode
		systemVersion = &device.CodeSystemVersion
		systemID = device.CodeSystemID
		valueID = device.CatalogItemID
		mappingID = device.MappingID
	}
	if surgery != nil {
		kind = "SURGERY"
		operatorID = &surgery.OperatorPractitionerID
		anesthetistID = surgery.AnesthetistPractitionerID
		roomID = surgery.OperatingRoomServiceDefinitionID
		criterionID = surgery.SpecialCircumstanceCodeSystemID
		criterionVersion = surgery.SpecialCircumstanceCodeSystemVersion
		codes = surgery.SpecialCircumstanceCodes
	}
	tag, err := tx.Exec(ctx, `INSERT INTO claim.claim_line_specialty
      (tenant_id,claim_line_id,version_id,item_kind,device_barcode,device_code_system_id,device_code_system_code,device_code_system_version,device_code_value_id,
       device_mapping_id,operator_practitioner_id,anesthetist_practitioner_id,
       operating_room_service_definition_id,criterion_code_system_id,criterion_code_system_version,special_circumstance_codes)
       SELECT $1,l.id,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15 FROM claim.claim_line l
       WHERE l.tenant_id=$1 AND l.version_id=$2 AND l.line_no=$16`, tenantID, versionID, kind, barcode, systemID, systemCode, systemVersion, valueID,
		mappingID, operatorID, anesthetistID, roomID, criterionID, criterionVersion, codes, lineNo)
	if err != nil {
		return fmt.Errorf("claim: save line specialty: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("claim: save line specialty: line %d absent", lineNo)
	}
	return nil
}

func loadClaimLineSpecialties(ctx context.Context, tx pgx.Tx, tenantID, versionID uuid.UUID,
	lines []application.LineRecord,
) error {
	if len(lines) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT x.claim_line_id,x.item_kind,x.device_barcode,x.device_code_system_id,
      x.device_code_value_id,x.device_mapping_id,x.device_code_system_code,x.device_code_system_version,
      x.operator_practitioner_id,x.anesthetist_practitioner_id,x.operating_room_service_definition_id,
      x.criterion_code_system_id,x.criterion_code_system_version,x.special_circumstance_codes
      FROM claim.claim_line_specialty x
      WHERE x.tenant_id=$1 AND x.version_id=$2`, tenantID, versionID)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := make(map[uuid.UUID]*application.LineRecord, len(lines))
	for i := range lines {
		byID[lines[i].ID] = &lines[i]
	}
	for rows.Next() {
		var lineID uuid.UUID
		var kind string
		var barcode, systemCode, systemVersion, criterionVersion *string
		var systemID, valueID, mappingID, operatorID, anesthetistID, roomID, criterionID uuid.NullUUID
		var codes []string
		if err := rows.Scan(&lineID, &kind, &barcode, &systemID, &valueID, &mappingID, &systemCode, &systemVersion,
			&operatorID, &anesthetistID, &roomID, &criterionID, &criterionVersion, &codes); err != nil {
			return err
		}
		line := byID[lineID]
		if line == nil {
			continue
		}
		if kind == "DEVICE" {
			line.DeviceItem = &application.DeviceItem{Barcode: derefText(barcode), CodeSystemCode: derefText(systemCode),
				CodeSystemVersion: derefText(systemVersion), CodeSystemID: uuidPtr(systemID), CatalogItemID: uuidPtr(valueID), MappingID: uuidPtr(mappingID)}
		}
		if kind == "SURGERY" {
			line.Surgery = &application.SurgeryItem{OperatorPractitionerID: operatorID.UUID,
				AnesthetistPractitionerID: uuidPtr(anesthetistID), OperatingRoomServiceDefinitionID: uuidPtr(roomID),
				SpecialCircumstanceCodeSystemID: uuidPtr(criterionID), SpecialCircumstanceCodeSystemVersion: criterionVersion,
				SpecialCircumstanceCodes: codes}
		}
	}
	return rows.Err()
}

func derefText(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
