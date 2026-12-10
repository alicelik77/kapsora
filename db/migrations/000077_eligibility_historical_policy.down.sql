-- Existing eligibility content must be removed through normal policy administration
-- before rolling this registry key back.
ALTER TABLE platform.health_finance_policy_content
 DROP CONSTRAINT health_finance_policy_content_field_key_historical_check,
 DROP CONSTRAINT health_finance_policy_content_value_kind_historical_check,
 DROP CONSTRAINT health_finance_policy_content_integer_range_historical_check,
 DROP CONSTRAINT health_finance_policy_content_payer_field_scope;
ALTER TABLE platform.health_finance_policy_content
 ADD CONSTRAINT health_finance_policy_content_field_key_check CHECK (field_key IN (
  'health.inpatient.backdate_days','health.inpatient.future_days',
  'billing.allocation_tolerance','billing.invoice_requires_image',
  'billing.batch_min_invoices','billing.batch_max_invoices',
  'billing.batch_decision_threshold','billing.settlement_checker_threshold',
  'billing.reimbursement_duplicate_window_days')),
 ADD CONSTRAINT health_finance_policy_content_value_kind_check CHECK (
  (field_key IN ('health.inpatient.backdate_days','health.inpatient.future_days','billing.batch_min_invoices','billing.batch_max_invoices','billing.reimbursement_duplicate_window_days')
   AND value_integer IS NOT NULL AND value_boolean IS NULL AND value_money IS NULL AND currency_code IS NULL)
  OR (field_key='billing.invoice_requires_image' AND value_boolean IS NOT NULL AND value_integer IS NULL AND value_money IS NULL AND currency_code IS NULL)
  OR (field_key IN ('billing.allocation_tolerance','billing.batch_decision_threshold','billing.settlement_checker_threshold')
   AND value_money IS NOT NULL AND value_integer IS NULL AND value_boolean IS NULL AND currency_code IS NOT NULL AND currency_code ~ '^[A-Z]{3}$')),
 ADD CONSTRAINT health_finance_policy_content_integer_range_check CHECK (value_integer IS NULL OR
  (field_key IN ('health.inpatient.backdate_days','health.inpatient.future_days') AND value_integer BETWEEN 0 AND 3650) OR
  (field_key IN ('billing.batch_min_invoices','billing.batch_max_invoices') AND value_integer BETWEEN 1 AND 5000) OR
  (field_key='billing.reimbursement_duplicate_window_days' AND value_integer BETWEEN 1 AND 1825)),
 ADD CONSTRAINT health_finance_policy_content_payer_field_scope CHECK (scope_type='tenant' OR field_key IN (
  'health.inpatient.backdate_days','health.inpatient.future_days',
  'billing.allocation_tolerance','billing.invoice_requires_image',
  'billing.batch_min_invoices','billing.batch_max_invoices','billing.batch_decision_threshold'));
