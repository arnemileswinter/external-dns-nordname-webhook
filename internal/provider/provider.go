// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

// Package provider implements the ExternalDNS provider interface on top of the NordName API.
//
// NordName has no update operation, so an update adds the new values first and then deletes
// the old ones: the name never resolves to nothing. Several zones are served at once; each
// record goes to the most specific zone its name belongs to. Record contents are compared in
// one canonical form (see content.go), so long TXT values and host names with or without a
// trailing dot cause no endless diffs. NS and SOA records, records NordName marks
// as locked, and names outside the configured zones are never touched.
package provider

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	log "github.com/sirupsen/logrus"
	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"
	"sigs.k8s.io/external-dns/provider"

	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/nordname"
)

// API is the part of the NordName client the provider uses.
type API interface {
	Zone(ctx context.Context, zone string) ([]nordname.Record, error)
	Add(ctx context.Context, zone, name, rtype string, ttl int64, content string) error
	Delete(ctx context.Context, zone, id string) error
}

// Config holds the provider settings.
type Config struct {
	// Zones are the NordName zones (domains) to manage, e.g. "example.com".
	Zones []string
	// TTLMin and TTLMax are NordName's allowed TTL range; TTLs are clamped into it.
	TTLMin, TTLMax int64
	// DryRun logs changes instead of making them.
	DryRun bool
}

// DefaultTTLMin and DefaultTTLMax are NordName's documented TTL bounds.
const (
	DefaultTTLMin int64 = 3600
	DefaultTTLMax int64 = 604800
)

// ErrRefused marks a change the provider will never make (NS/SOA, a name outside the zones).
var ErrRefused = errors.New("refused")

var never = map[string]bool{"NS": true, "SOA": true}

// Provider is the NordName ExternalDNS provider.
type Provider struct {
	provider.BaseProvider
	api    API
	zones  []string
	min    int64
	max    int64
	dryRun bool
	mu     sync.Mutex // keeps the add/delete pairs of one ApplyChanges together
}

// New validates the config and returns a provider.
func New(api API, cfg Config) (*Provider, error) {
	if len(cfg.Zones) == 0 {
		return nil, errors.New("at least one zone is required")
	}
	zones := make([]string, 0, len(cfg.Zones))
	for _, z := range cfg.Zones {
		z = normalize(z)
		if z == "" || !strings.Contains(z, ".") {
			return nil, fmt.Errorf("invalid zone %q", z)
		}
		zones = append(zones, z)
	}
	// Longest first, so a nested zone wins over its parent.
	sort.Slice(zones, func(i, j int) bool { return len(zones[i]) > len(zones[j]) })
	if cfg.TTLMin == 0 {
		cfg.TTLMin = DefaultTTLMin
	}
	if cfg.TTLMax == 0 {
		cfg.TTLMax = DefaultTTLMax
	}
	if cfg.TTLMin < 1 || cfg.TTLMax < cfg.TTLMin {
		return nil, fmt.Errorf("invalid TTL range %d..%d", cfg.TTLMin, cfg.TTLMax)
	}
	return &Provider{api: api, zones: zones, min: cfg.TTLMin, max: cfg.TTLMax, dryRun: cfg.DryRun}, nil
}

// GetDomainFilter tells ExternalDNS which domains this provider serves.
func (p *Provider) GetDomainFilter() endpoint.DomainFilterInterface {
	return endpoint.NewDomainFilter(p.zones)
}

func normalize(name string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
}

// zoneOf returns the managed zone a name belongs to.
func (p *Provider) zoneOf(fqdn string) (string, bool) {
	fqdn = normalize(fqdn)
	for _, z := range p.zones {
		if fqdn == z || strings.HasSuffix(fqdn, "."+z) {
			return z, true
		}
	}
	return "", false
}

// fqdn turns a NordName record name ("@", a label, or a full name) into a full name.
func fqdn(name, zone string) string {
	name = normalize(name)
	if name == "@" || name == "" || name == zone {
		return zone
	}
	if strings.HasSuffix(name, "."+zone) {
		return name
	}
	return name + "." + zone
}

// relative turns a full name into NordName's form ("@" for the apex).
func relative(name, zone string) string {
	name = normalize(name)
	if name == zone {
		return "@"
	}
	return strings.TrimSuffix(name, "."+zone)
}

func (p *Provider) ttl(t endpoint.TTL) int64 {
	v := int64(t)
	if v < p.min {
		return p.min
	}
	if v > p.max {
		return p.max
	}
	return v
}

func managed(r nordname.Record) bool { return !never[strings.ToUpper(r.Type)] && !r.Locked }

// Records returns the managed records of all zones, grouped into endpoints.
func (p *Provider) Records(ctx context.Context) ([]*endpoint.Endpoint, error) {
	type key struct{ name, rtype string }
	groups := map[key]*endpoint.Endpoint{}
	for _, z := range p.zones {
		recs, err := p.api.Zone(ctx, z)
		if err != nil {
			return nil, err
		}
		for _, r := range recs {
			if !managed(r) {
				continue
			}
			k := key{fqdn(r.Name, z), strings.ToUpper(r.Type)}
			ep, ok := groups[k]
			if !ok {
				ep = endpoint.NewEndpointWithTTL(k.name, k.rtype, endpoint.TTL(r.TTL))
				groups[k] = ep
			}
			ep.Targets = append(ep.Targets, canonical(k.rtype, r.Content))
		}
	}
	out := make([]*endpoint.Endpoint, 0, len(groups))
	for _, ep := range groups {
		sort.Strings(ep.Targets)
		out = append(out, ep)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DNSName != out[j].DNSName {
			return out[i].DNSName < out[j].DNSName
		}
		return out[i].RecordType < out[j].RecordType
	})
	return out, nil
}

// AdjustEndpoints clamps TTLs into NordName's range and puts targets into the canonical form
// Records uses, so ExternalDNS sees no endless diff.
func (p *Provider) AdjustEndpoints(eps []*endpoint.Endpoint) ([]*endpoint.Endpoint, error) {
	for _, ep := range eps {
		ep.RecordTTL = endpoint.TTL(p.ttl(ep.RecordTTL))
		for i, t := range ep.Targets {
			ep.Targets[i] = canonical(ep.RecordType, t)
		}
	}
	return eps, nil
}

// check refuses endpoints the provider must not change and returns their zone.
func (p *Provider) check(ep *endpoint.Endpoint) (string, error) {
	if never[strings.ToUpper(ep.RecordType)] {
		return "", fmt.Errorf("%w: %s %s (NS and SOA are never changed)", ErrRefused, ep.RecordType, ep.DNSName)
	}
	z, ok := p.zoneOf(ep.DNSName)
	if !ok {
		return "", fmt.Errorf("%w: %s is outside the managed zones", ErrRefused, ep.DNSName)
	}
	return z, nil
}

// ApplyChanges creates, updates and deletes records. Every endpoint is checked before the first
// change, so a refused endpoint leaves the zone untouched.
func (p *Provider) ApplyChanges(ctx context.Context, changes *plan.Changes) error {
	if changes == nil {
		return nil
	}
	if len(changes.UpdateOld) != len(changes.UpdateNew) {
		return fmt.Errorf("%w: %d old and %d new update endpoints", ErrRefused, len(changes.UpdateOld), len(changes.UpdateNew))
	}
	for _, list := range [][]*endpoint.Endpoint{changes.Create, changes.UpdateOld, changes.UpdateNew, changes.Delete} {
		for _, ep := range list {
			if _, err := p.check(ep); err != nil {
				return err
			}
		}
	}
	if !changes.HasChanges() {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	current := map[string][]nordname.Record{}
	zoneRecords := func(z string) ([]nordname.Record, error) {
		if recs, ok := current[z]; ok {
			return recs, nil
		}
		recs, err := p.api.Zone(ctx, z)
		if err != nil {
			return nil, err
		}
		var m []nordname.Record
		for _, r := range recs {
			if managed(r) {
				m = append(m, r)
			}
		}
		current[z] = m
		return m, nil
	}
	existing := func(ep *endpoint.Endpoint) (string, []nordname.Record, error) {
		z, _ := p.zoneOf(ep.DNSName)
		recs, err := zoneRecords(z)
		if err != nil {
			return "", nil, err
		}
		name := normalize(ep.DNSName)
		var out []nordname.Record
		for _, r := range recs {
			if fqdn(r.Name, z) == name && strings.EqualFold(r.Type, ep.RecordType) {
				out = append(out, r)
			}
		}
		return z, out, nil
	}
	have := func(ep *endpoint.Endpoint) (map[string]bool, error) {
		_, recs, err := existing(ep)
		if err != nil {
			return nil, err
		}
		m := map[string]bool{}
		for _, r := range recs {
			m[canonical(ep.RecordType, r.Content)] = true
		}
		return m, nil
	}
	add := func(ep *endpoint.Endpoint, skip map[string]bool) error {
		z, _ := p.zoneOf(ep.DNSName)
		rtype := strings.ToUpper(ep.RecordType)
		done := map[string]bool{}
		for _, t := range ep.Targets {
			c := canonical(rtype, t)
			if skip[c] || done[c] {
				continue
			}
			done[c] = true
			content := toAPI(rtype, c)
			log.Infof("add %s %s %q (ttl %d)", ep.DNSName, rtype, content, p.ttl(ep.RecordTTL))
			if p.dryRun {
				continue
			}
			if err := p.api.Add(ctx, z, relative(ep.DNSName, z), rtype, p.ttl(ep.RecordTTL), content); err != nil {
				return err
			}
		}
		return nil
	}
	remove := func(ep *endpoint.Endpoint, keep map[string]bool) error {
		gone := map[string]bool{}
		for _, t := range ep.Targets {
			if c := canonical(ep.RecordType, t); !keep[c] {
				gone[c] = true
			}
		}
		z, recs, err := existing(ep)
		if err != nil {
			return err
		}
		for _, r := range recs {
			if !gone[canonical(ep.RecordType, r.Content)] {
				continue
			}
			log.Infof("delete %s %s %q (id %s)", ep.DNSName, ep.RecordType, r.Content, r.ID)
			if p.dryRun {
				continue
			}
			if err := p.api.Delete(ctx, z, r.ID); err != nil {
				return err
			}
		}
		return nil
	}
	targets := func(ep *endpoint.Endpoint) map[string]bool {
		m := map[string]bool{}
		for _, t := range ep.Targets {
			m[canonical(ep.RecordType, t)] = true
		}
		return m
	}

	for _, ep := range changes.Create {
		h, err := have(ep)
		if err != nil {
			return err
		}
		if err := add(ep, h); err != nil {
			return err
		}
	}
	for i, oldEp := range changes.UpdateOld {
		newEp := changes.UpdateNew[i]
		if p.ttl(oldEp.RecordTTL) == p.ttl(newEp.RecordTTL) {
			// Add what is new first, then delete what is gone.
			h, err := have(newEp)
			if err != nil {
				return err
			}
			if err := add(newEp, h); err != nil {
				return err
			}
			if err := remove(oldEp, targets(newEp)); err != nil {
				return err
			}
		} else {
			// A TTL change replaces the records: NordName cannot change a TTL in place.
			if err := remove(oldEp, nil); err != nil {
				return err
			}
			if err := add(newEp, nil); err != nil {
				return err
			}
		}
	}
	for _, ep := range changes.Delete {
		if err := remove(ep, nil); err != nil {
			return err
		}
	}
	return nil
}
