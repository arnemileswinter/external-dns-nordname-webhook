// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import "testing"

func TestCanonical(t *testing.T) {
	for _, c := range []struct{ rtype, in, canon, api string }{
		{"TXT", `v=spf1 -all`, `"v=spf1 -all"`, `v=spf1 -all`},
		{"TXT", `"v=spf1 -all"`, `"v=spf1 -all"`, `v=spf1 -all`},
		{"TXT", `"ab" "cd"`, `"abcd"`, `abcd`},
		{"TXT", `"say \"hi\""`, `"say \"hi\""`, `say "hi"`},
		{"TXT", `"unbalanced`, `"unbalanced"`, `unbalanced`},
		{"TXT", `"a" b`, `"a\" b"`, `a" b`},
		{"CNAME", "Key1.Provider.Example.", "key1.provider.example", "key1.provider.example."},
		{"MX", "10 Mail.Example.org.", "10 mail.example.org", "10 mail.example.org."},
		{"MX", "0 .", "0 .", "0 ."},
		{"MX", "mail.example.org", "mail.example.org", "mail.example.org"},
		{"SRV", "0 1 993 imap.example.org", "0 1 993 imap.example.org", "0 1 993 imap.example.org."},
		{"CAA", ` 0 issue "letsencrypt.org" `, `0 issue "letsencrypt.org"`, `0 issue "letsencrypt.org"`},
		{"A", "192.0.2.1", "192.0.2.1", "192.0.2.1"},
	} {
		got := canonical(c.rtype, c.in)
		if got != c.canon {
			t.Errorf("canonical(%s, %q) = %q, want %q", c.rtype, c.in, got, c.canon)
		}
		if api := toAPI(c.rtype, got); api != c.api {
			t.Errorf("toAPI(%s, %q) = %q, want %q", c.rtype, got, api, c.api)
		}
		if again := canonical(c.rtype, toAPI(c.rtype, got)); again != got && c.rtype != "TXT" {
			t.Errorf("%s %q does not round-trip: %q", c.rtype, got, again)
		}
	}
}
