DROP TRIGGER IF EXISTS guard_mock_clock_advance ON fiscal.mock_mailbox_clock;
DROP TRIGGER IF EXISTS guard_mock_sla_provenance ON fiscal.mock_response_sla;
DROP FUNCTION IF EXISTS fiscal.guard_mock_clock_advance();
DROP FUNCTION IF EXISTS fiscal.guard_mock_sla_provenance();
DROP INDEX IF EXISTS workflow.uq_mock_fiscal_work_item;
DROP TABLE IF EXISTS fiscal.mock_response_sla_event;
DROP TABLE IF EXISTS fiscal.mock_response_sla;
DROP TABLE IF EXISTS fiscal.mock_mailbox_clock;
