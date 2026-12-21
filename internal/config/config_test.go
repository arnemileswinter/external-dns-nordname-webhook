// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func noFile(string) ([]byte, error) { return nil, errors.New("no file") }

func TestDefaults(t *testing.T) {
	c, err := FromEnv(env(map[string]string{"NORDNAME_API_KEY": "k", "DOMAIN_FILTER": "example.com, example.org"}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	want := &Config{
		APIKey: "k", APIURL: "https://api.nordname.fi/api/v3", Zones: []string{"example.com", "example.org"},
		TTLMin: 3600, TTLMax: 604800, ProviderAddr: "127.0.0.1:8888", HealthAddr: ":8080",
		ReadTimeout: 30 * time.Second, WriteTimeout: 120 * time.Second, LogLevel: "info", LogFormat: "text",
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("\ngot  %+v\nwant %+v", c, want)
	}
}

func TestKeyFromFile(t *testing.T) {
	read := func(p string) ([]byte, error) {
		if p == "/secret/key" {
			return []byte("from-file\n"), nil
		}
		return nil, errors.New("missing")
	}
	c, err := FromEnv(env(map[string]string{"NORDNAME_API_KEY_FILE": "/secret/key", "DOMAIN_FILTER": "example.com"}), read)
	if err != nil || c.APIKey != "from-file" {
		t.Fatalf("%v %v", c, err)
	}
	if _, err := FromEnv(env(map[string]string{"NORDNAME_API_KEY": "k", "NORDNAME_API_KEY_FILE": "/secret/key", "DOMAIN_FILTER": "example.com"}), read); err == nil {
		t.Fatal("both key and key file accepted")
	}
}

func TestErrors(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"no key":    {"DOMAIN_FILTER": "example.com"},
		"no zones":  {"NORDNAME_API_KEY": "k"},
		"bad ttl":   {"NORDNAME_API_KEY": "k", "DOMAIN_FILTER": "example.com", "TTL_MIN": "x"},
		"bad dry":   {"NORDNAME_API_KEY": "k", "DOMAIN_FILTER": "example.com", "DRY_RUN": "maybe"},
		"bad time":  {"NORDNAME_API_KEY": "k", "DOMAIN_FILTER": "example.com", "READ_TIMEOUT": "soon"},
		"bad wtime": {"NORDNAME_API_KEY": "k", "DOMAIN_FILTER": "example.com", "WRITE_TIMEOUT": "later"},
	} {
		if _, err := FromEnv(env(m), noFile); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
