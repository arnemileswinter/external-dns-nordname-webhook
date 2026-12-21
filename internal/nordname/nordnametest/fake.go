// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

// Package nordnametest is an in-memory fake of the DNS part of the NordName API v3, for tests.
// It behaves like the documented API: records are added with query parameters, deleted by id,
// NS, SOA and locked records cannot be deleted, and TTLs outside 3600..604800 are rejected.
package nordnametest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Record is a stored record.
type Record struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	TTL     int64  `json:"ttl"`
	Content string `json:"content"`
	Locked  bool   `json:"locked"`
}

// Call is one request the fake received.
type Call struct{ Method, Op string }

// Server is the fake API.
type Server struct {
	*httptest.Server
	Key   string
	Zones []string

	mu      sync.Mutex
	records map[string][]Record
	next    int
	calls   []Call
	fail    int
}

// New starts a fake holding the given zones (the first is the default for Put and Records),
// each with its NS and SOA records.
func New(key string, zones ...string) *Server {
	s := &Server{Key: key, Zones: zones, next: 1, records: map[string][]Record{}}
	for _, z := range zones {
		s.PutIn(z, "@", "NS", 3600, "dns1.nordname.net.", false)
		s.PutIn(z, "@", "NS", 3600, "dns2.nordname.net.", false)
		s.PutIn(z, "@", "SOA", 3600, "ns.example. admin.example. 1 86400 3600 2419200 3600", false)
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

// BaseURL is the base URL to give the client.
func (s *Server) BaseURL() string { return s.URL + "/api/v3" }

// Put stores a record directly in the first zone.
func (s *Server) Put(name, rtype string, ttl int64, content string, locked bool) {
	s.PutIn(s.Zones[0], name, rtype, ttl, content, locked)
}

// PutIn stores a record directly in zone.
func (s *Server) PutIn(zone, name, rtype string, ttl int64, content string, locked bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[zone] = append(s.records[zone], Record{ID: "r" + strconv.Itoa(s.next), Name: name, Type: rtype, TTL: ttl, Content: content, Locked: locked})
	s.next++
}

// Fail makes every later request answer with status (0 to stop).
func (s *Server) Fail(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = status
}

// Mutations returns the add and delete calls received so far.
func (s *Server) Mutations() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Call
	for _, c := range s.calls {
		if c.Method != http.MethodGet {
			out = append(out, c)
		}
	}
	return out
}

// ResetCalls forgets the calls received so far.
func (s *Server) ResetCalls() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

// Records returns RecordsIn for the first zone.
func (s *Server) Records(rtype string) []string { return s.RecordsIn(s.Zones[0], rtype) }

// RecordsIn returns "name type ttl content" lines of zone, sorted, optionally of one type only.
func (s *Server) RecordsIn(zone, rtype string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.records[zone] {
		if rtype == "" || r.Type == rtype {
			out = append(out, fmt.Sprintf("%s %s %d %s", r.Name, r.Type, r.TTL, r.Content))
		}
	}
	sort.Strings(out)
	return out
}

func (s *Server) reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) problem(w http.ResponseWriter, status int, detail string) {
	s.reply(w, status, map[string]any{"status": status, "detail": detail})
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	s.calls = append(s.calls, Call{r.Method, op})
	if r.Header.Get("Authorization") != "token "+s.Key {
		s.problem(w, http.StatusUnauthorized, "invalid token")
		return
	}
	if s.fail != 0 {
		s.problem(w, s.fail, "boom")
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v3/domain/"), "/")
	zone := parts[0]
	if _, ok := s.records[zone]; !ok || len(parts) != 2 {
		s.problem(w, http.StatusNotFound, "Zone for this domain not found")
		return
	}
	q := r.URL.Query()
	switch {
	case r.Method == http.MethodGet && op == "get_dns_zone":
		s.reply(w, http.StatusOK, s.records[zone])
	case r.Method == http.MethodPost && op == "add_dns_record":
		for _, k := range []string{"type", "ttl", "content"} {
			if !q.Has(k) {
				s.problem(w, http.StatusBadRequest, "missing "+k)
				return
			}
		}
		ttl, err := strconv.ParseFloat(q.Get("ttl"), 64)
		if err != nil || ttl < 3600 || ttl > 604800 {
			s.problem(w, http.StatusBadRequest, "ttl out of range")
			return
		}
		name := q.Get("name")
		if name == "" {
			name = "@"
		}
		rec := Record{ID: "r" + strconv.Itoa(s.next), Name: name, Type: q.Get("type"), TTL: int64(ttl), Content: q.Get("content")}
		s.next++
		s.records[zone] = append(s.records[zone], rec)
		s.reply(w, http.StatusOK, rec)
	case r.Method == http.MethodDelete && op == "delete_dns_record":
		for i, rec := range s.records[zone] {
			if rec.ID == q.Get("id") {
				if rec.Type == "NS" || rec.Type == "SOA" || rec.Locked {
					s.problem(w, http.StatusBadRequest, "cannot delete")
					return
				}
				s.records[zone] = append(s.records[zone][:i], s.records[zone][i+1:]...)
				s.reply(w, http.StatusOK, map[string]any{"status": 200, "detail": "Success"})
				return
			}
		}
		s.problem(w, http.StatusBadRequest, "no such record")
	default:
		s.problem(w, http.StatusNotFound, "no route")
	}
}
