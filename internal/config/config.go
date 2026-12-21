// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

// Package config reads the webhook settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/nordname"
	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/provider"
)

// Config holds all settings.
type Config struct {
	APIKey       string
	APIURL       string
	Zones        []string
	TTLMin       int64
	TTLMax       int64
	DryRun       bool
	ProviderAddr string
	HealthAddr   string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	LogLevel     string
	LogFormat    string
}

// FromEnv reads the settings. getenv and readFile are os.Getenv and os.ReadFile, injectable for tests.
func FromEnv(getenv func(string) string, readFile func(string) ([]byte, error)) (*Config, error) {
	get := func(k, def string) string {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
		return def
	}
	c := &Config{
		APIURL:       get("NORDNAME_API_URL", nordname.DefaultBaseURL),
		ProviderAddr: get("WEBHOOK_ADDR", "127.0.0.1:8888"),
		HealthAddr:   get("HEALTH_ADDR", ":8080"),
		LogLevel:     get("LOG_LEVEL", "info"),
		LogFormat:    get("LOG_FORMAT", "text"),
	}

	c.APIKey = strings.TrimSpace(getenv("NORDNAME_API_KEY"))
	if f := get("NORDNAME_API_KEY_FILE", ""); f != "" {
		if c.APIKey != "" {
			return nil, errors.New("set NORDNAME_API_KEY or NORDNAME_API_KEY_FILE, not both")
		}
		b, err := readFile(f)
		if err != nil {
			return nil, fmt.Errorf("NORDNAME_API_KEY_FILE: %w", err)
		}
		c.APIKey = strings.TrimSpace(string(b))
	}
	if c.APIKey == "" {
		return nil, errors.New("NORDNAME_API_KEY or NORDNAME_API_KEY_FILE is required")
	}

	for _, z := range strings.Split(get("DOMAIN_FILTER", ""), ",") {
		if z = strings.TrimSpace(z); z != "" {
			c.Zones = append(c.Zones, z)
		}
	}
	if len(c.Zones) == 0 {
		return nil, errors.New("DOMAIN_FILTER is required: a comma-separated list of NordName zones, e.g. example.com")
	}

	var err error
	if c.TTLMin, err = intVar(get, "TTL_MIN", provider.DefaultTTLMin); err != nil {
		return nil, err
	}
	if c.TTLMax, err = intVar(get, "TTL_MAX", provider.DefaultTTLMax); err != nil {
		return nil, err
	}
	if c.DryRun, err = strconv.ParseBool(get("DRY_RUN", "false")); err != nil {
		return nil, fmt.Errorf("DRY_RUN: %w", err)
	}
	if c.ReadTimeout, err = time.ParseDuration(get("READ_TIMEOUT", "30s")); err != nil {
		return nil, fmt.Errorf("READ_TIMEOUT: %w", err)
	}
	if c.WriteTimeout, err = time.ParseDuration(get("WRITE_TIMEOUT", "120s")); err != nil {
		return nil, fmt.Errorf("WRITE_TIMEOUT: %w", err)
	}
	return c, nil
}

func intVar(get func(string, string) string, k string, def int64) (int64, error) {
	v, err := strconv.ParseInt(get(k, strconv.FormatInt(def, 10)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return v, nil
}
