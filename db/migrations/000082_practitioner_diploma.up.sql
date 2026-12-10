ALTER TABLE provider.practitioner
    ADD COLUMN diploma_number text,
    ADD CONSTRAINT ck_practitioner_diploma_number
        CHECK (diploma_number IS NULL OR (length(diploma_number) BETWEEN 3 AND 80 AND diploma_number ~ '^[A-Za-z0-9/. -]+$'));

ALTER TABLE provider.provider_profile
    ADD COLUMN require_practitioner_diploma_number boolean NOT NULL DEFAULT false;
