// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

package provider_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"
	"sigs.k8s.io/external-dns/provider/webhook/api"

	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/nordname"
	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/nordname/nordnametest"
	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/provider"
)

const (
	zone  = "example.com"
	zone2 = "example.net" // a second zone, e.g. one that carries mail
	key   = "test-key"
)

// harness runs the provider behind ExternalDNS's own webhook server code, against the fake API.
type harness struct {
	t    *testing.T
	fake *nordnametest.Server
	p    *provider.Provider
	srv  *httptest.Server
}

func newHarness(t *testing.T, dryRun bool) *harness {
	t.Helper()
	fake := nordnametest.New(key, zone, zone2)
	t.Cleanup(fake.Close)
	c, err := nordname.New(fake.BaseURL(), key, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := provider.New(c, provider.Config{Zones: []string{zone, zone2}, DryRun: dryRun})
	if err != nil {
		t.Fatal(err)
	}
	ws := &api.WebhookServer{Provider: p}
	mux := http.NewServeMux()
	mux.HandleFunc("/", ws.NegotiateHandler)
	mux.HandleFunc(api.UrlRecords, ws.RecordsHandler)
	mux.HandleFunc(api.UrlAdjustEndpoints, ws.AdjustEndpointsHandler)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &harness{t: t, fake: fake, p: p, srv: srv}
}

func (h *harness) do(method, path string, body any, out any) int {
	h.t.Helper()
	var r *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	} else {
		r = bytes.NewReader(nil)
	}
	req, _ := http.NewRequestWithContext(h.t.Context(), method, h.srv.URL+path, r)
	req.Header.Set("Accept", api.MediaTypeFormatAndVersion)
	req.Header.Set("Content-Type", api.MediaTypeFormatAndVersion)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			h.t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func (h *harness) apply(c plan.Changes) int { return h.do(http.MethodPost, "/records", c, nil) }

func (h *harness) records() []*endpoint.Endpoint {
	var eps []*endpoint.Endpoint
	if st := h.do(http.MethodGet, "/records", nil, &eps); st != http.StatusOK {
		h.t.Fatalf("GET /records: %d", st)
	}
	return eps
}

func ep(name, rtype string, ttl int64, targets ...string) *endpoint.Endpoint {
	return endpoint.NewEndpointWithTTL(name, rtype, endpoint.TTL(ttl), targets...)
}

func equal(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\ngot  %q\nwant %q", got, want)
	}
}

func ops(calls []nordnametest.Call) []string {
	var out []string
	for _, c := range calls {
		out = append(out, c.Op)
	}
	return out
}

func TestNegotiateReturnsDomainFilter(t *testing.T) {
	h := newHarness(t, false)
	var df endpoint.DomainFilter
	if st := h.do(http.MethodGet, "/", nil, &df); st != http.StatusOK {
		t.Fatalf("status %d", st)
	}
	if !df.Match("www.example.com") || df.Match("example.org") {
		t.Fatalf("domain filter %+v", df)
	}
}

func TestRecordsHideNSSOAAndLocked(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Put("www", "A", 3600, "192.0.2.1", false)
	h.fake.Put("www", "A", 3600, "192.0.2.2", false)
	h.fake.Put("mail", "A", 3600, "192.0.2.9", true)
	got := h.records()
	if len(got) != 1 || got[0].DNSName != "www.example.com" || got[0].RecordType != "A" ||
		!reflect.DeepEqual([]string(got[0].Targets), []string{"192.0.2.1", "192.0.2.2"}) || got[0].RecordTTL != 3600 {
		t.Fatalf("got %v", got)
	}
}

func TestCreateApexWildcardCAAAndTXT(t *testing.T) {
	h := newHarness(t, false)
	st := h.apply(plan.Changes{Create: []*endpoint.Endpoint{
		ep("www.example.com", "A", 0, "192.0.2.1"),
		ep("*.apps.example.com", "A", 0, "192.0.2.1"),
		ep("example.com", "CAA", 0, `0 issue "letsencrypt.org"`),
		ep("a-www.example.com", "TXT", 0, `"heritage=external-dns,external-dns/owner=default"`),
	}})
	if st != http.StatusNoContent {
		t.Fatalf("status %d", st)
	}
	equal(t, append(h.fake.Records("A"), append(h.fake.Records("CAA"), h.fake.Records("TXT")...)...), []string{
		"*.apps A 3600 192.0.2.1",
		"www A 3600 192.0.2.1",
		`@ CAA 3600 0 issue "letsencrypt.org"`,
		"a-www TXT 3600 heritage=external-dns,external-dns/owner=default",
	})
	for _, e := range h.records() {
		if e.RecordType == "TXT" && e.Targets[0] != `"heritage=external-dns,external-dns/owner=default"` {
			t.Fatalf("TXT read back as %q", e.Targets[0])
		}
	}
}

func TestTXTReadBackWhetherQuotedOrNot(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Put("a", "TXT", 3600, `"quoted"`, false)
	h.fake.Put("b", "TXT", 3600, `bare`, false)
	got := map[string]string{}
	for _, e := range h.records() {
		got[e.DNSName] = e.Targets[0]
	}
	if got["a.example.com"] != `"quoted"` || got["b.example.com"] != `"bare"` {
		t.Fatalf("got %v", got)
	}
}

func TestCreateIsIdempotent(t *testing.T) {
	h := newHarness(t, false)
	c := plan.Changes{Create: []*endpoint.Endpoint{ep("www.example.com", "A", 0, "192.0.2.1")}}
	h.apply(c)
	h.apply(c)
	equal(t, h.fake.Records("A"), []string{"www A 3600 192.0.2.1"})
}

func TestUpdateAddsBeforeItDeletes(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Put("www", "A", 3600, "192.0.2.1", false)
	h.fake.ResetCalls()
	st := h.apply(plan.Changes{
		UpdateOld: []*endpoint.Endpoint{ep("www.example.com", "A", 3600, "192.0.2.1")},
		UpdateNew: []*endpoint.Endpoint{ep("www.example.com", "A", 3600, "192.0.2.2")},
	})
	if st != http.StatusNoContent {
		t.Fatalf("status %d", st)
	}
	equal(t, ops(h.fake.Mutations()), []string{"add_dns_record", "delete_dns_record"})
	equal(t, h.fake.Records("A"), []string{"www A 3600 192.0.2.2"})
}

func TestUpdateKeepsUnchangedTargets(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Put("www", "A", 3600, "192.0.2.1", false)
	h.fake.Put("www", "A", 3600, "192.0.2.2", false)
	h.fake.ResetCalls()
	h.apply(plan.Changes{
		UpdateOld: []*endpoint.Endpoint{ep("www.example.com", "A", 3600, "192.0.2.1", "192.0.2.2")},
		UpdateNew: []*endpoint.Endpoint{ep("www.example.com", "A", 3600, "192.0.2.2", "192.0.2.3")},
	})
	equal(t, h.fake.Records("A"), []string{"www A 3600 192.0.2.2", "www A 3600 192.0.2.3"})
	if n := len(h.fake.Mutations()); n != 2 {
		t.Fatalf("%d mutations, want 2", n)
	}
}

func TestTTLChangeReplacesRecord(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Put("www", "A", 3600, "192.0.2.1", false)
	h.apply(plan.Changes{
		UpdateOld: []*endpoint.Endpoint{ep("www.example.com", "A", 3600, "192.0.2.1")},
		UpdateNew: []*endpoint.Endpoint{ep("www.example.com", "A", 7200, "192.0.2.1")},
	})
	equal(t, h.fake.Records("A"), []string{"www A 7200 192.0.2.1"})
}

func TestDeleteOnlyTheGivenTargets(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Put("old", "A", 3600, "192.0.2.1", false)
	h.fake.Put("old", "A", 3600, "192.0.2.2", false)
	h.apply(plan.Changes{Delete: []*endpoint.Endpoint{ep("old.example.com", "A", 3600, "192.0.2.1")}})
	equal(t, h.fake.Records("A"), []string{"old A 3600 192.0.2.2"})
}

func TestNeverTouchesNSOrSOA(t *testing.T) {
	h := newHarness(t, false)
	before := h.fake.Records("")
	for _, c := range []plan.Changes{
		{Create: []*endpoint.Endpoint{ep("example.com", "NS", 0, "evil.example.")}},
		{Delete: []*endpoint.Endpoint{ep("example.com", "NS", 0, "dns1.nordname.net.")}},
		{Delete: []*endpoint.Endpoint{ep("example.com", "SOA", 0, "x")}},
	} {
		if st := h.apply(c); st == http.StatusNoContent {
			t.Fatalf("accepted %+v", c)
		}
	}
	equal(t, h.fake.Records(""), before)
	if m := h.fake.Mutations(); len(m) != 0 {
		t.Fatalf("mutations: %v", m)
	}
}

func TestRefusesNamesOutsideTheZoneBeforeAnyChange(t *testing.T) {
	h := newHarness(t, false)
	for _, name := range []string{"example.org", "example.com.example.org", "badexample.com"} {
		st := h.apply(plan.Changes{Create: []*endpoint.Endpoint{
			ep("ok.example.com", "A", 0, "192.0.2.1"), // valid, but must not be applied either
			ep(name, "A", 0, "192.0.2.1"),
		}})
		if st == http.StatusNoContent {
			t.Fatalf("accepted %s", name)
		}
	}
	if m := h.fake.Mutations(); len(m) != 0 {
		t.Fatalf("mutations: %v", m)
	}
}

func TestLockedRecordsAreNeverDeleted(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Put("mail", "A", 3600, "192.0.2.9", true)
	h.apply(plan.Changes{Delete: []*endpoint.Endpoint{ep("mail.example.com", "A", 3600, "192.0.2.9")}})
	if m := h.fake.Mutations(); len(m) != 0 {
		t.Fatalf("mutations: %v", m)
	}
}

func TestAdjustEndpointsClampsTTL(t *testing.T) {
	h := newHarness(t, false)
	var out []*endpoint.Endpoint
	st := h.do(http.MethodPost, "/adjustendpoints", []*endpoint.Endpoint{
		ep("a.example.com", "A", 0, "192.0.2.1"),
		ep("b.example.com", "A", 10_000_000, "192.0.2.1"),
		ep("c.example.com", "A", 7200, "192.0.2.1"),
	}, &out)
	if st != http.StatusOK {
		t.Fatalf("status %d", st)
	}
	var ttls []int64
	for _, e := range out {
		ttls = append(ttls, int64(e.RecordTTL))
	}
	if !reflect.DeepEqual(ttls, []int64{3600, 604800, 7200}) {
		t.Fatalf("ttls %v", ttls)
	}
}

func TestAPIErrorsAreServerErrors(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Fail(http.StatusServiceUnavailable)
	if st := h.do(http.MethodGet, "/records", nil, nil); st != http.StatusInternalServerError {
		t.Fatalf("GET status %d", st)
	}
	if st := h.apply(plan.Changes{Create: []*endpoint.Endpoint{ep("www.example.com", "A", 0, "192.0.2.1")}}); st != http.StatusInternalServerError {
		t.Fatalf("POST status %d", st)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Put("old", "A", 3600, "192.0.2.1", false)
	h.apply(plan.Changes{
		Create: []*endpoint.Endpoint{ep("www.example.com", "A", 0, "192.0.2.1")},
		Delete: []*endpoint.Endpoint{ep("old.example.com", "A", 3600, "192.0.2.1")},
	})
	if m := h.fake.Mutations(); len(m) != 0 {
		t.Fatalf("mutations: %v", m)
	}
}

func TestMultipleZonesNestedWins(t *testing.T) {
	_, err := provider.New(nil, provider.Config{Zones: []string{"example.com", "sub.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{nil, {""}, {"com"}} {
		if _, err := provider.New(nil, provider.Config{Zones: bad}); err == nil {
			t.Errorf("zones %q accepted", bad)
		}
	}
	if _, err := provider.New(nil, provider.Config{Zones: []string{"example.com"}, TTLMin: 10, TTLMax: 5}); err == nil ||
		!strings.Contains(err.Error(), "TTL") {
		t.Errorf("bad TTL range accepted: %v", err)
	}
}

// adjust runs endpoints through /adjustendpoints, as ExternalDNS does with desired endpoints.
func (h *harness) adjust(eps ...*endpoint.Endpoint) []*endpoint.Endpoint {
	h.t.Helper()
	var out []*endpoint.Endpoint
	if st := h.do(http.MethodPost, "/adjustendpoints", eps, &out); st != http.StatusOK {
		h.t.Fatalf("adjust: %d", st)
	}
	return out
}

// settles checks that desired endpoints, once applied, read back exactly as AdjustEndpoints
// returns them: otherwise ExternalDNS would plan an update on every loop.
func settles(t *testing.T, h *harness, desired ...*endpoint.Endpoint) {
	t.Helper()
	adjusted := h.adjust(desired...)
	if st := h.apply(plan.Changes{Create: adjusted}); st != http.StatusNoContent {
		t.Fatalf("apply: %d", st)
	}
	got := map[string]*endpoint.Endpoint{}
	for _, e := range h.records() {
		got[e.DNSName+" "+e.RecordType] = e
	}
	for _, want := range adjusted {
		g := got[want.DNSName+" "+want.RecordType]
		if g == nil {
			t.Fatalf("%s %s not read back", want.DNSName, want.RecordType)
		}
		if !g.Targets.Same(want.Targets) || g.RecordTTL != want.RecordTTL {
			t.Fatalf("%s %s: read back %q ttl %d, desired %q ttl %d", want.DNSName, want.RecordType,
				g.Targets, g.RecordTTL, want.Targets, want.RecordTTL)
		}
	}
	// A second apply of the same changes is a no-op.
	h.fake.ResetCalls()
	h.apply(plan.Changes{Create: adjusted})
	if m := h.fake.Mutations(); len(m) != 0 {
		t.Fatalf("second apply mutated: %v", m)
	}
}

func TestMailRecordsSettle(t *testing.T) {
	h := newHarness(t, false)
	settles(t, h,
		ep("example.net", "MX", 3600, "10 mailserver.example.org.", "20 backup.example.org"),
		ep("example.net", "TXT", 3600, `v=spf1 include:_spf.example.org -all`),
		ep("_dmarc.example.net", "TXT", 3600, `"v=DMARC1; p=reject; rua=mailto:dmarc@example.net"`),
		ep("sel1._domainkey.example.net", "CNAME", 3600, "key1.provider.example."),
		ep("autoconfig.example.net", "CNAME", 3600, "Mail.Provider.Example"),
	)
	equal(t, h.fake.RecordsIn(zone2, "MX"), []string{
		"@ MX 3600 10 mailserver.example.org.",
		"@ MX 3600 20 backup.example.org.",
	})
	equal(t, h.fake.RecordsIn(zone2, "CNAME"), []string{
		"autoconfig CNAME 3600 mail.provider.example.",
		"sel1._domainkey CNAME 3600 key1.provider.example.",
	})
	equal(t, h.fake.RecordsIn(zone2, "TXT"), []string{
		"@ TXT 3600 v=spf1 include:_spf.example.org -all",
		"_dmarc TXT 3600 v=DMARC1; p=reject; rua=mailto:dmarc@example.net",
	})
	equal(t, h.fake.Records("MX"), nil) // nothing landed in the other zone
}

func TestSRVAndCAASettle(t *testing.T) {
	h := newHarness(t, false)
	settles(t, h,
		ep("_imaps._tcp.example.net", "SRV", 3600, "0 1 993 imap.example.org."),
		ep("example.net", "CAA", 3600, `0 issue "letsencrypt.org"`),
	)
	equal(t, h.fake.RecordsIn(zone2, "SRV"), []string{"_imaps._tcp SRV 3600 0 1 993 imap.example.org."})
}

func TestEachRecordGoesToItsZone(t *testing.T) {
	h := newHarness(t, false)
	h.apply(plan.Changes{Create: []*endpoint.Endpoint{
		ep("www.example.com", "A", 0, "192.0.2.1"),
		ep("www.example.net", "A", 0, "192.0.2.2"),
		ep("example.net", "A", 0, "192.0.2.3"),
	}})
	equal(t, h.fake.RecordsIn(zone, "A"), []string{"www A 3600 192.0.2.1"})
	equal(t, h.fake.RecordsIn(zone2, "A"), []string{"@ A 3600 192.0.2.3", "www A 3600 192.0.2.2"})
	var names []string
	for _, e := range h.records() {
		names = append(names, e.DNSName)
	}
	equal(t, names, []string{"example.net", "www.example.com", "www.example.net"})
}

func TestNestedZoneWinsOverParent(t *testing.T) {
	fake := nordnametest.New(key, "example.com", "sub.example.com")
	defer fake.Close()
	c, _ := nordname.New(fake.BaseURL(), key, nil)
	p, err := provider.New(c, provider.Config{Zones: []string{"example.com", "sub.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ApplyChanges(t.Context(), &plan.Changes{Create: []*endpoint.Endpoint{
		ep("www.sub.example.com", "A", 0, "192.0.2.1"),
	}}); err != nil {
		t.Fatal(err)
	}
	equal(t, fake.RecordsIn("sub.example.com", "A"), []string{"www A 3600 192.0.2.1"})
	equal(t, fake.RecordsIn("example.com", "A"), nil)
}

// A 2048-bit DKIM key is longer than one 255-byte TXT string. However it is written (one long
// string, or split into quoted strings) and however NordName returns it, it must read back the
// same, so ExternalDNS sees no diff.
func TestLongTXTRoundTrips(t *testing.T) {
	dkim := strings.Repeat("MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA", 9) // 396 chars
	whole := "v=DKIM1; k=rsa; p=" + dkim
	split := `"` + whole[:255] + `" "` + whole[255:] + `"`

	for name, desired := range map[string]string{"one string": whole, "quoted": `"` + whole + `"`, "split": split} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, false)
			settles(t, h, ep("sel2._domainkey.example.net", "TXT", 3600, desired))
			equal(t, h.fake.RecordsIn(zone2, "TXT"), []string{"sel2._domainkey TXT 3600 " + whole})
		})
	}
	for name, stored := range map[string]string{"stored split": split, "stored quoted": `"` + whole + `"`, "stored plain": whole} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, false)
			h.fake.PutIn(zone2, "sel2._domainkey", "TXT", 3600, stored, false)
			adjusted := h.adjust(ep("sel2._domainkey.example.net", "TXT", 3600, split))
			got := h.records()
			if len(got) != 1 || !got[0].Targets.Same(adjusted[0].Targets) {
				t.Fatalf("read %q, desired %q", got[0].Targets, adjusted[0].Targets)
			}
			// Deleting finds it, whichever form it was stored in.
			h.apply(plan.Changes{Delete: adjusted})
			equal(t, h.fake.RecordsIn(zone2, "TXT"), nil)
		})
	}
}

func TestRegistryTXTUnchanged(t *testing.T) {
	h := newHarness(t, false)
	reg := `"heritage=external-dns,external-dns/owner=default,external-dns/resource=crd/default/mail"`
	out := h.adjust(ep("a-mail.example.net", "TXT", 0, reg))
	if out[0].Targets[0] != reg {
		t.Fatalf("registry TXT changed to %q", out[0].Targets[0])
	}
}
