-- Admit the generic historical eligibility lookback to the published policy registry.
DO $$
DECLARE c text;
BEGIN
 SELECT conname INTO c FROM pg_constraint WHERE conrelid='platform.health_finance_policy_content'::regclass
  AND contype='c' AND pg_get_constraintdef(oid) LIKE '%health.inpatient.backdate_days%'
  AND pg_get_constraintdef(oid) NOT LIKE '%value_integer%'
  AND pg_get_constraintdef(oid) NOT LIKE '%scope_type%';
 IF c IS NULL THEN RAISE EXCEPTION 'policy key constraint missing'; END IF;
 EXECUTE format('ALTER TABLE platform.health_finance_policy_content DROP CONSTRAINT %I', c);
 SELECT conname INTO c FROM pg_constraint WHERE conrelid='platform.health_finance_policy_content'::regclass
  AND contype='c' AND pg_get_constraintdef(oid) LIKE '%value_integer IS NOT NULL%';
 IF c IS NULL THEN RAISE EXCEPTION 'policy value kind constraint missing'; END IF;
 EXECUTE format('ALTER TABLE platform.health_finance_policy_content DROP CONSTRAINT %I', c);
 SELECT conname INTO c FROM pg_constraint WHERE conrelid='platform.health_finance_policy_content'::regclass
  AND contype='c' AND pg_get_constraintdef(oid) LIKE '%value_integer IS NULL%'
  AND pg_get_constraintdef(oid) LIKE '%3650%'
  AND pg_get_constraintdef(oid) NOT LIKE '%value_integer IS NOT NULL%';
 IF c IS NULL THEN RAISE EXCEPTION 'policy integer range constraint missing'; END IF;
 EXECUTE format('ALTER TABLE platform.health_finance_policy_content DROP CONSTRAINT %I', c);
END $$;
ALTER TABLE platform.health_finance_policy_content
 ADD CONSTRAINT health_finance_policy_content_field_key_historical_check CHECK (field_key IN (
  'health.inpatient.backdate_days','health.inpatient.future_days',
  'billing.allocation_tolerance','billing.invoice_requires_image',
  'billing.batch_min_invoices','billing.batch_max_invoices',
  'billing.batch_decision_threshold','billing.settlement_checker_threshold',
  'billing.reimbursement_duplicate_window_days','eligibility.historical_lookback_days')),
 ADD CONSTRAINT health_finance_policy_content_value_kind_historical_check CHECK (
  (field_key IN ('health.inpatient.backdate_days','health.inpatient.future_days','billing.batch_min_invoices','billing.batch_max_invoices','billing.reimbursement_duplicate_window_days','eligibility.historical_lookback_days')
   AND value_integer IS NOT NULL AND value_boolean IS NULL AND value_money IS NULL AND currency_code IS NULL)
  OR (field_key='billing.invoice_requires_image' AND value_boolean IS NOT NULL AND value_integer IS NULL AND value_money IS NULL AND currency_code IS NULL)
  OR (field_key IN ('billing.allocation_tolerance','billing.batch_decision_threshold','billing.settlement_checker_threshold')
   AND value_money IS NOT NULL AND value_integer IS NULL AND value_boolean IS NULL AND currency_code IS NOT NULL AND currency_code ~ '^[A-Z]{3}$')),
 ADD CONSTRAINT health_finance_policy_content_integer_range_historical_check CHECK (value_integer IS NULL OR
  (field_key IN ('health.inpatient.backdate_days','health.inpatient.future_days','eligibility.historical_lookback_days') AND value_integer BETWEEN 0 AND 3650) OR
  (field_key IN ('billing.batch_min_invoices','billing.batch_max_invoices') AND value_integer BETWEEN 1 AND 5000) OR
  (field_key='billing.reimbursement_duplicate_window_days' AND value_integer BETWEEN 1 AND 1825));
ALTER TABLE platform.health_finance_policy_content
 DROP CONSTRAINT health_finance_policy_content_payer_field_scope,
 ADD CONSTRAINT health_finance_policy_content_payer_field_scope CHECK (scope_type='tenant' OR field_key IN (
  'health.inpatient.backdate_days','health.inpatient.future_days',
  'billing.allocation_tolerance','billing.invoice_requires_image',
  'billing.batch_min_invoices','billing.batch_max_invoices','billing.batch_decision_threshold',
  'eligibility.historical_lookback_days'));
