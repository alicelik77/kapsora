ALTER TABLE health.inpatient_stay
    ADD COLUMN medical_report_id uuid,
    ADD CONSTRAINT fk_inpatient_stay_medical_report
        FOREIGN KEY (tenant_id, medical_report_id)
        REFERENCES health.medical_report(tenant_id, id) ON DELETE RESTRICT;
