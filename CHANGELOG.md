# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow
[Semantic Versioning](https://semver.org/).

## [0.1.1] - 2026-12-21

### Security

- Build with Go 1.27.5 (GO-2026-7038 and other standard library fixes).
- golang.org/x/net v0.64.0 (GO-2026-7051).

## [Unreleased]

### Added

- ExternalDNS webhook provider for NordName DNS (API v3).
- Several zones at once; records go to the most specific matching zone.
- A, AAAA, CNAME, TXT, MX, SRV and CAA records; long TXT values round-trip without diffs.
- Add-before-delete updates; NS, SOA, locked records and foreign names are never touched.
- TTL clamping, dry run, API key from a file, health and readiness endpoints.
- Signed multi-arch images and binaries with SBOMs.
