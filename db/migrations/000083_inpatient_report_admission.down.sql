ALTER TABLE health.inpatient_stay DROP CONSTRAINT fk_inpatient_stay_medical_report;
ALTER TABLE health.inpatient_stay DROP COLUMN medical_report_id;
