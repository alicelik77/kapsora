DROP TABLE IF EXISTS fiscal.mock_event;
DROP TABLE IF EXISTS fiscal.mock_run;
DROP TABLE IF EXISTS fiscal.mock_entry;
DROP TABLE IF EXISTS fiscal.mock_mailbox;
DROP FUNCTION IF EXISTS fiscal.guard_mock_entry_identity();
DROP FUNCTION IF EXISTS fiscal.guard_mock_mailbox_identity();
DELETE FROM iam.role_permission WHERE permission_code='fiscal.mock.manage';
DELETE FROM iam.permission WHERE code='fiscal.mock.manage';
