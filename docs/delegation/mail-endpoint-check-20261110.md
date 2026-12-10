# Bioindex mail endpoint check

The operator supplied the mailbox `hello@bioindex.net` and three successive server names. A read-only SMTP greeting, EHLO and STARTTLS handshake was performed from the development computer on 2026-11-10. No authentication or message submission was performed. No password is stored in this report.

| Endpoint | Verified result |
| --- | --- |
| `boston.celikhost.com:587` | STARTTLS certificate hostname mismatch; do not disable certificate checks to use this name. |
| `mail.boston.celikhost.com:587` | Certificate verification passed, TLS 1.3. This is also the hostname shown in the operator's panel screenshot. |
| `mail.celikhost.com:587` | Certificate verification passed, TLS 1.3. |

Use `mail.boston.celikhost.com:587` with STARTTLS when configuring the verified service. This result proves connectivity only from the development computer. It does not prove connectivity from the CelikPanel application sandbox or mailbox authentication/delivery.

The supplied panel policy blocks SMTP ports 25, 465 and 587 for hosted applications. The application keeps its panel SMTP guard. A server operator must provide a supported allowed relay/HTTPS transport or an explicit panel policy change before hosted SMTP can be enabled and validated. The manual invitation handoff mode is separate and never reports an email as sent.

The operator has not yet explicitly requested a test message to be sent. The previously asked question remains unanswered on that point; no external mail was sent.
