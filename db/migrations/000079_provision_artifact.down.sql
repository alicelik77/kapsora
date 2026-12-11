DROP TABLE IF EXISTS service.provision_access;
DROP TABLE IF EXISTS service.provision_signature;
DROP TABLE IF EXISTS service.provision_artifact;
DROP TABLE IF EXISTS service.provision_template;
DELETE FROM iam.role_permission WHERE permission_code IN ('provision.generate','provision.sign');
DELETE FROM iam.permission WHERE code IN ('provision.generate','provision.sign');
