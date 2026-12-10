ALTER TABLE provider.provider_profile DROP COLUMN require_practitioner_diploma_number;
ALTER TABLE provider.practitioner DROP CONSTRAINT ck_practitioner_diploma_number;
ALTER TABLE provider.practitioner DROP COLUMN diploma_number;
