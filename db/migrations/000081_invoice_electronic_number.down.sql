DROP TABLE IF EXISTS billing.invoice_electronic_number_event;
DROP TABLE IF EXISTS billing.provider_einvoice_capability;
DROP FUNCTION IF EXISTS billing.guard_provider_einvoice_capability();
DROP INDEX IF EXISTS billing.uq_invoice_electronic_number_live;
ALTER TABLE billing.invoice DROP CONSTRAINT IF EXISTS ck_invoice_electronic_number;
ALTER TABLE billing.invoice DROP COLUMN IF EXISTS electronic_invoice_number;
