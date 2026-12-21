# Contributing

Thanks for helping. Issues and pull requests are welcome.

## Before you start

For anything larger than a small fix, open an issue first so we can agree on the approach.
Report security problems privately, see [SECURITY.md](SECURITY.md).

## Development

You need Go (the version in `go.mod`). Optional: GoReleaser and Docker for `make snapshot`.

```sh
make test    # go test -race ./...
make lint    # golangci-lint
make build
```

The tests run against `internal/nordname/nordnametest`, an in-memory fake of the NordName API,
and through ExternalDNS's own webhook server code. No NordName account is needed. A change to
how records are written or compared needs a test that shows the records settle: written once,
read back the same, and no change on the next loop (see `settles` in
`internal/provider/provider_test.go`).

## Pull requests

- One topic per pull request, with tests.
- Add a line to `CHANGELOG.md` under "Unreleased" when users notice the change.
- Sign off your commits (`git commit -s`): you certify the
  [Developer Certificate of Origin](https://developercertificate.org/).
- CI must pass: tests, lint, govulncheck, CodeQL and a snapshot build.

## Releases

Maintainers tag `vX.Y.Z` on `main`. The release workflow builds the binaries and multi-arch
image, writes SBOMs, signs with cosign (keyless) and publishes to GitHub Releases and ghcr.io.
