# external-dns-nordname-webhook

An [ExternalDNS](https://github.com/kubernetes-sigs/external-dns) webhook provider for
[NordName](https://nordname.com) DNS. ExternalDNS keeps DNS records in step with your Kubernetes
resources; this webhook lets it manage zones hosted at NordName through the NordName API v3.

It runs as a sidecar of ExternalDNS, the standard
[webhook provider](https://kubernetes-sigs.github.io/external-dns/latest/docs/tutorials/webhook-provider/)
setup. It is not an official NordName project.

## Features

- Several zones at once; each record goes to the most specific zone its name belongs to.
- Record types A, AAAA, CNAME, TXT, MX, SRV and CAA, tested. Mail zones work: MX, SPF and DMARC
  TXT records, DKIM keys as long TXT values or as CNAMEs to a mail provider.
- Long TXT values (DKIM keys over 255 bytes, written as one string or as several quoted strings)
  read back unchanged, so ExternalDNS sees no diff on every loop.
- Updates add the new values before deleting the old ones (NordName has no update call), so a
  name never resolves to nothing during a change.
- Never touches NS or SOA records, records NordName marks as locked, or names outside the
  configured zones. A change set with any such record is refused as a whole.
- TTLs are clamped to NordName's range (3600 to 604800 seconds).
- Dry-run mode, structured logs, the API key from a file, and a distroless image that runs as
  non-root with a read-only root file system. Release images and checksums are signed with
  cosign (keyless) and come with SBOMs.

## Install

Use the official ExternalDNS Helm chart with the webhook provider. Create a NordName API key in
your NordName account, and store it in a Secret (here `nordname-api`, key `api-key`), for example
with your secrets operator or:

```sh
kubectl -n external-dns create secret generic nordname-api --from-literal=api-key="$NORDNAME_API_KEY"
```

Then, with [`deploy/values.yaml`](deploy/values.yaml):

```sh
helm repo add external-dns https://kubernetes-sigs.github.io/external-dns/
helm upgrade --install external-dns external-dns/external-dns -n external-dns -f deploy/values.yaml
```

The webhook's provider API listens on `127.0.0.1:8888` inside the pod, so only ExternalDNS can
reach it. Probes use `/healthz` and `/readyz` on port 8080.

ExternalDNS manages only A, AAAA and CNAME records unless told otherwise. For mail records add
`--managed-record-types` for each type you need (see the values file).

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `NORDNAME_API_KEY` | | API key. Or use `NORDNAME_API_KEY_FILE`. |
| `NORDNAME_API_KEY_FILE` | | File holding the API key, e.g. a mounted Secret. |
| `DOMAIN_FILTER` | | Required. Comma-separated zones to manage, e.g. `example.com,example.net`. |
| `NORDNAME_API_URL` | `https://api.nordname.fi/api/v3` | API base URL; the test system is `https://api.ote.nordname.fi/api/v3`. |
| `TTL_MIN`, `TTL_MAX` | `3600`, `604800` | TTL range; TTLs outside it are clamped. |
| `DRY_RUN` | `false` | Log changes without making them. |
| `WEBHOOK_ADDR` | `127.0.0.1:8888` | Provider API address. Keep it on localhost. |
| `HEALTH_ADDR` | `:8080` | `/healthz` and `/readyz`. |
| `READ_TIMEOUT`, `WRITE_TIMEOUT` | `30s`, `120s` | Provider API server timeouts. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `LOG_FORMAT` | `text` | `text` or `json`. |

## Records

Targets use the ExternalDNS forms:

| Type | Target | Example |
|---|---|---|
| A, AAAA | address | `192.0.2.1` |
| CNAME | host name | `key1.provider.example` |
| TXT | value, quoted or not; long values may be split into quoted strings | `"v=spf1 include:_spf.example.org -all"` |
| MX | `<preference> <host>` | `10 mail.example.org` |
| SRV | `<priority> <weight> <port> <host>` | `0 1 993 imap.example.org` |
| CAA | `<flags> <tag> "<value>"` | `0 issue "letsencrypt.org"` |

Host names are sent to NordName fully qualified (with a trailing dot) and compared without it,
in lower case. TXT values are sent without the outer quotes, as one value; ExternalDNS sees them
quoted. See [`deploy/examples/mail-records.yaml`](deploy/examples/mail-records.yaml) for a mail
zone as a `DNSEndpoint`.

NordName also accepts ALIAS, TLSA, SSHFP, HTTPS and SVCB records. The webhook passes them through
as given but does not test them. It never creates NS or SOA records: NordName does not allow it,
so subdomain delegation is not possible through this webhook.

### Not verified against the live API yet

The NordName API documentation does not say:

- the content format of MX and SRV records (there is no separate priority field; the webhook
  sends `10 mail.example.org.` in `content`),
- how TXT values longer than 255 bytes are stored and returned (the webhook sends the whole
  value and reads back plain, quoted or split forms alike),
- whether record names come back relative (`www`, `@`) or fully qualified (both are read).

Please report what you see with `LOG_LEVEL=debug` if a record keeps changing on every loop.

## Development

```sh
make test    # unit and API tests against an in-memory fake of the NordName API
make lint
make build
make snapshot   # multi-arch binaries and images with GoReleaser, nothing published
```

See [CONTRIBUTING.md](CONTRIBUTING.md). Releases are tags `vX.Y.Z`; the release workflow builds,
signs and publishes them.

## Verifying a release

```sh
cosign verify ghcr.io/arnemileswinter/external-dns-nordname-webhook:v0.1.0 \
  --certificate-identity-regexp '^https://github.com/arnemileswinter/external-dns-nordname-webhook/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## License

Apache License 2.0, see [LICENSE](LICENSE). NordName is a trademark of its owner; this project
is not affiliated with it.
