DROP TABLE IF EXISTS fiscal.review_event;
DROP TABLE IF EXISTS fiscal.review_inbox;
DROP FUNCTION IF EXISTS fiscal.guard_review_inbox();
DELETE FROM iam.role_permission WHERE permission_code='fiscal.edocument.import';
DELETE FROM iam.permission WHERE code='fiscal.edocument.import';
DROP SCHEMA IF EXISTS fiscal;
