---
title: dns-recon
description: Gather and interpret DNS records for a target domain.
---

For the target domain, collect at least:

- A and AAAA records (note any unusual TTLs)
- MX records and their priority
- NS records and whether they are authoritative
- TXT records (SPF, DKIM, DMARC, domain-verification tokens)
- A passive check on subdomains via certificate-transparency logs when allowed

Summarise: provider fingerprint, mail posture, and any TXT strings that
identify a tenant (e.g. `MS=ms1234`, `atlassian-domain-verification`).
