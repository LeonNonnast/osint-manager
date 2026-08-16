---
title: whois-analysis
description: Interpret WHOIS records and flag registration anomalies.
---

When you receive a WHOIS record:

1. Identify the registrar and the creation / expiration dates.
2. Note the registrant organisation (or "redacted" / proxy).
3. Flag any of: registration in the last 30 days, expiry within 14 days,
   privacy-proxy mismatch, or a country that does not match the target's
   operating region.
4. Cite the WHOIS server and query time for every claim.
5. Never infer identity from a registrant name alone — note it as a lead, not
   a fact.
