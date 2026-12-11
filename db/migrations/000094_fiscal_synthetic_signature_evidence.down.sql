DROP TABLE fiscal.signature_attempt;
DROP TABLE fiscal.signature_evidence;
DELETE FROM iam.role_permission WHERE permission_code='fiscal.signature.verify';
DELETE FROM iam.permission WHERE code='fiscal.signature.verify';
