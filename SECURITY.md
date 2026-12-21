# Security policy

## Supported versions

Only the latest release gets security fixes.

## Reporting a vulnerability

Please do not open a public issue. Report it privately through
[GitHub security advisories](https://github.com/arnemileswinter/external-dns-nordname-webhook/security/advisories/new).
You will get an answer within 7 days. Never include a real API key in a report.

## Design notes

- The provider API listens on localhost only by default; only the ExternalDNS container in the
  same pod should reach it. It has no authentication of its own, like every ExternalDNS webhook.
- The NordName API key is read from the environment or a file and is never logged; API error
  messages are scrubbed of it.
- The webhook refuses to change NS and SOA records and names outside its configured zones.
- Release artifacts are signed with cosign (keyless, GitHub OIDC) and ship with SBOMs.
