// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"strings"
)

// Record contents have one canonical form, used in three places: the targets Records returns,
// the targets AdjustEndpoints returns for desired endpoints, and every comparison in
// ApplyChanges. ExternalDNS compares targets as strings, so both sides must agree, or a plan
// would never settle.
//
// Canonical forms:
//   - TXT: one quoted string holding the whole value. `"a" "b"` (a value split into
//     255-byte strings) and `ab` both become `"ab"`.
//   - CNAME: the host name, lower case, without the trailing dot.
//   - MX: `<preference> <host>`, host as for CNAME.
//   - SRV: `<priority> <weight> <port> <host>`, host as for CNAME.
//   - anything else: the value with outer spaces removed.
//
// Towards the API, host names get a trailing dot (fully qualified, never read as relative to
// the zone) and TXT values are sent as the plain value without quotes.

func canonical(rtype, v string) string {
	v = strings.TrimSpace(v)
	switch strings.ToUpper(rtype) {
	case "TXT":
		return quoteTXT(txtValue(v))
	case "CNAME":
		return host(v)
	case "MX":
		return lastFieldHost(v, 2)
	case "SRV":
		return lastFieldHost(v, 4)
	default:
		return v
	}
}

func toAPI(rtype, canon string) string {
	switch strings.ToUpper(rtype) {
	case "TXT":
		return txtValue(canon)
	case "CNAME":
		return fqdnDot(canon)
	case "MX":
		return dotLastField(canon, 2)
	case "SRV":
		return dotLastField(canon, 4)
	default:
		return canon
	}
}

func host(h string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), ".")) }

func fqdnDot(h string) string { return strings.TrimSuffix(h, ".") + "." }

// dotLastField makes the host in the last of n fields fully qualified; other shapes stay as given.
func dotLastField(v string, n int) string {
	f := strings.Fields(v)
	if len(f) != n {
		return v
	}
	f[n-1] = fqdnDot(f[n-1])
	return strings.Join(f, " ")
}

// lastFieldHost normalizes the host in the last of n space-separated fields. Values of another
// shape are left alone (and NordName will refuse them).
func lastFieldHost(v string, n int) string {
	f := strings.Fields(v)
	if len(f) != n {
		return v
	}
	f[n-1] = host(f[n-1])
	if f[n-1] == "" {
		f[n-1] = "." // null MX / SRV "no service" target
	}
	return strings.Join(f, " ")
}

// txtValue returns the logical value of a TXT record: the character-strings of a presentation
// form like `"v=DKIM1; k=rsa; " "p=MIIB..."` joined, with escapes resolved. A value that is not
// in quoted form is returned as it is.
func txtValue(v string) string {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, `"`) {
		return v
	}
	var b strings.Builder
	in, esc := false, false
	for _, r := range v {
		switch {
		case esc:
			b.WriteRune(r)
			esc = false
		case in && r == '\\':
			esc = true
		case r == '"':
			in = !in
		case in:
			b.WriteRune(r)
		case r == ' ' || r == '\t':
			// between character-strings
		default:
			// Text outside quotes: not a list of quoted strings, keep it as given.
			return strings.TrimSuffix(strings.TrimPrefix(v, `"`), `"`)
		}
	}
	if in || esc {
		return strings.TrimSuffix(strings.TrimPrefix(v, `"`), `"`)
	}
	return b.String()
}

func quoteTXT(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
