# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- ExternalDNS webhook provider for NordName DNS (API v3).
- Several zones at once; records go to the most specific matching zone.
- A, AAAA, CNAME, TXT, MX, SRV and CAA records; long TXT values round-trip without diffs.
- Add-before-delete updates; NS, SOA, locked records and foreign names are never touched.
- TTL clamping, dry run, API key from a file, health and readiness endpoints.
- Signed multi-arch images and binaries with SBOMs.
