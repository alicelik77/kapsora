# Synthetic signature test material

`signed_invoice.xml` was generated in a disposable development directory with Python SignXML 5.2.0 and `cryptography` using a temporary 2048-bit RSA test root and leaf. It derives from the GİB UBL-TR basic invoice sample after removing only its instance schema hint and replacing the placeholder extension child with the enveloped XMLDSig. It uses `Reference URI=""`, RSA-SHA256, SHA-256 digest, and Exclusive Canonical XML 1.0. Independent SignXML verification and libxml2 XSD validation passed. `second_reference_invoice.xml` adds and re-signs a second unresolved reference; SignXML rejects it, while raw `goxmldsig` v1.6.1 accepts the first valid reference, which motivates the package's one-reference policy.

`root.cert.txt` and `leaf.cert.txt` are public test certificates only. Their private keys were generated in the operating system temporary directory and are not checked in. These files are not a runtime trust configuration or a fiscal trust anchor.

