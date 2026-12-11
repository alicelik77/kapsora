import hashlib
from datetime import datetime, timedelta, timezone
from pathlib import Path

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from cryptography.x509.oid import NameOID
from lxml import etree
from signxml import XMLSigner, methods, XMLVerifier

base = Path(__file__).parent.parent / "internal/fiscal/signature/testdata"
out = base / "v2"
out.mkdir(exist_ok=True)
at = datetime(2026, 11, 12, 12, 0, tzinfo=timezone.utc)
root_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
leaf_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
root_name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "Kapsora Test Revocation Root v2")])
leaf_name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "Synthetic Fiscal Signer v2")])
root_ski = x509.SubjectKeyIdentifier.from_public_key(root_key.public_key())
root = (x509.CertificateBuilder().subject_name(root_name).issuer_name(root_name)
        .public_key(root_key.public_key()).serial_number(2001)
        .not_valid_before(at-timedelta(days=1)).not_valid_after(at+timedelta(days=365))
        .add_extension(x509.BasicConstraints(ca=True, path_length=0), critical=True)
        .add_extension(x509.KeyUsage(digital_signature=False, content_commitment=False, key_encipherment=False,
            data_encipherment=False, key_agreement=False, key_cert_sign=True, crl_sign=True,
            encipher_only=False, decipher_only=False), critical=True)
        .add_extension(root_ski, critical=False).sign(root_key, hashes.SHA256()))
leaf = (x509.CertificateBuilder().subject_name(leaf_name).issuer_name(root_name)
        .public_key(leaf_key.public_key()).serial_number(2002)
        .not_valid_before(at-timedelta(days=1)).not_valid_after(at+timedelta(days=30))
        .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
        .add_extension(x509.KeyUsage(digital_signature=True, content_commitment=False, key_encipherment=False,
            data_encipherment=False, key_agreement=False, key_cert_sign=False, crl_sign=False,
            encipher_only=False, decipher_only=False), critical=True)
        .add_extension(x509.SubjectKeyIdentifier.from_public_key(leaf_key.public_key()), critical=False)
        .add_extension(x509.AuthorityKeyIdentifier.from_issuer_subject_key_identifier(root_ski), critical=False)
        .sign(root_key, hashes.SHA256()))
root_der = root.public_bytes(serialization.Encoding.DER)
leaf_der = leaf.public_bytes(serialization.Encoding.DER)
(out / "root.cert.txt").write_bytes(root.public_bytes(serialization.Encoding.PEM))
(out / "leaf.cert.txt").write_bytes(leaf.public_bytes(serialization.Encoding.PEM))
for name, revoked in (("good.crl.der", False), ("revoked.crl.der", True)):
    builder = (x509.CertificateRevocationListBuilder().issuer_name(root_name)
        .last_update(at-timedelta(hours=1)).next_update(at+timedelta(days=1))
        .add_extension(x509.CRLNumber(1 if not revoked else 2), critical=False)
        .add_extension(x509.AuthorityKeyIdentifier.from_issuer_subject_key_identifier(root_ski), critical=False))
    if revoked:
        entry = (x509.RevokedCertificateBuilder().serial_number(leaf.serial_number)
            .revocation_date(at-timedelta(hours=2)).build())
        builder = builder.add_revoked_certificate(entry)
    (out / name).write_bytes(builder.sign(root_key, hashes.SHA256()).public_bytes(serialization.Encoding.DER))

root_xml = etree.parse(str(base / "signed_invoice.xml")).getroot()
ns = {"ds": "http://www.w3.org/2000/09/xmldsig#"}
cbc_ns = "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2"
old_uuid = "F47AC10B-58CC-4372-A567-0E02B2C3D479"
v2_uuid = "9EC7C81D-2D3F-4D8A-BC78-3F60E5A2974C"
uuid_nodes = root_xml.findall("{" + cbc_ns + "}UUID")
if len(uuid_nodes) != 1 or uuid_nodes[0].text != old_uuid or v2_uuid == old_uuid:
    raise ValueError("expected exactly one v1 root invoice UUID")
uuid_nodes[0].text = v2_uuid
sig = root_xml.xpath(".//ds:Signature", namespaces=ns)[0]
parent = sig.getparent()
index = parent.index(sig)
parent.remove(sig)
placeholder = etree.Element("{http://www.w3.org/2000/09/xmldsig#}Signature", nsmap={"ds": ns["ds"]})
placeholder.set("Id", "placeholder")
parent.insert(index, placeholder)
key_pem = leaf_key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption())
signed = XMLSigner(method=methods.enveloped, signature_algorithm="rsa-sha256", digest_algorithm="sha256",
    c14n_algorithm="http://www.w3.org/2001/10/xml-exc-c14n#").sign(root_xml, key=key_pem,
    cert=leaf.public_bytes(serialization.Encoding.PEM))
raw = etree.tostring(signed, xml_declaration=True, encoding="UTF-8")
(out / "signed_invoice.xml").write_bytes(raw)
XMLVerifier().verify(raw, x509_cert=leaf.public_bytes(serialization.Encoding.PEM))
for path in sorted(out.iterdir()):
    print(path.name, len(path.read_bytes()), hashlib.sha256(path.read_bytes()).hexdigest())
print("root_der_sha256", hashlib.sha256(root_der).hexdigest())
print("leaf_der_sha256", hashlib.sha256(leaf_der).hexdigest())
print("evaluation", at.isoformat())
