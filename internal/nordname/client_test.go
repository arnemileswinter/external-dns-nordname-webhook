// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

package nordname_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/nordname"
	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/nordname/nordnametest"
)

const key = "test-key-123"

func TestAddZoneDelete(t *testing.T) {
	fake := nordnametest.New(key, "example.com")
	defer fake.Close()
	c, err := nordname.New(fake.BaseURL(), key, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.Add(ctx, "example.com", "www", "A", 3600, "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	recs, err := c.Zone(ctx, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, r := range recs {
		if r.Name == "www" && r.Type == "A" && r.Content == "192.0.2.1" && r.TTL == 3600 {
			id = r.ID
		}
	}
	if id == "" {
		t.Fatalf("added record not in zone: %+v", recs)
	}
	if err := c.Delete(ctx, "example.com", id); err != nil {
		t.Fatal(err)
	}
	if got := fake.Records("A"); len(got) != 0 {
		t.Fatalf("record not deleted: %v", got)
	}
}

func TestRecordIDAndTTLAsNumbers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":42,"name":"@","type":"A","ttl":3600.0,"content":"192.0.2.1","locked":false}]`))
	}))
	defer srv.Close()
	c, _ := nordname.New(srv.URL, key, nil)
	recs, err := c.Zone(context.Background(), "example.com")
	if err != nil {
		t.Fatal(err)
	}
	if recs[0].ID != "42" || recs[0].TTL != 3600 {
		t.Fatalf("got %+v", recs[0])
	}
}

func TestErrorsNeverContainTheKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		// The fake echoes the key back, as a careless API might.
		_, _ = w.Write([]byte(`{"detail":"bad token ` + strings.TrimPrefix(r.Header.Get("Authorization"), "token ") + `"}`)) //nolint:gosec // test server
	}))
	defer srv.Close()
	c, _ := nordname.New(srv.URL, key, nil)
	_, err := c.Zone(context.Background(), "example.com")
	var apiErr *nordname.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnauthorized {
		t.Fatalf("want APIError 401, got %v", err)
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("error leaks the key: %v", err)
	}
}

func TestNewValidates(t *testing.T) {
	if _, err := nordname.New("", "", nil); err == nil {
		t.Error("empty key accepted")
	}
	if _, err := nordname.New("ftp://x", key, nil); err == nil {
		t.Error("ftp URL accepted")
	}
	if _, err := nordname.New("", key, nil); err != nil {
		t.Errorf("default URL: %v", err)
	}
}
