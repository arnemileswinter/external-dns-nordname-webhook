// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

// Package nordname is a small client for the DNS part of the NordName API v3.
//
// It uses three operations only: get_dns_zone, add_dns_record and delete_dns_record.
// The API key is sent as "Authorization: token <key>" and never appears in errors or logs.
package nordname

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the production endpoint of the NordName API v3.
const DefaultBaseURL = "https://api.nordname.fi/api/v3"

// Record is one DNS record as get_dns_zone returns it.
type Record struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	TTL     int64  `json:"ttl"`
	Content string `json:"content"`
	Locked  bool   `json:"locked"`
}

// UnmarshalJSON accepts the record id as a string or a number.
func (r *Record) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID      json.RawMessage `json:"id"`
		Name    string          `json:"name"`
		Type    string          `json:"type"`
		TTL     json.Number     `json:"ttl"`
		Content string          `json:"content"`
		Locked  bool            `json:"locked"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	id := strings.Trim(string(raw.ID), `"`)
	ttl, err := raw.TTL.Float64()
	if err != nil && raw.TTL != "" {
		return fmt.Errorf("record %s: ttl %q: %w", id, raw.TTL, err)
	}
	*r = Record{ID: id, Name: raw.Name, Type: raw.Type, TTL: int64(ttl), Content: raw.Content, Locked: raw.Locked}
	return nil
}

// APIError is a non-2xx answer of the NordName API.
type APIError struct {
	Method, Operation string
	Status            int
	Detail            string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("nordname %s %s: HTTP %d: %s", e.Method, e.Operation, e.Status, e.Detail)
}

// Client talks to the NordName API.
type Client struct {
	baseURL string
	key     string
	http    *http.Client
}

// New returns a client. baseURL defaults to DefaultBaseURL; httpClient defaults to one with a
// 30 second timeout.
func New(baseURL, key string, httpClient *http.Client) (*Client, error) {
	if key == "" {
		return nil, errors.New("nordname: API key is empty")
	}
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("nordname: invalid API URL %q", baseURL)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), key: key, http: httpClient}, nil
}

func (c *Client) call(ctx context.Context, method, zone, op string, query url.Values, out any) error {
	u := c.baseURL + "/domain/" + url.PathEscape(zone) + "/" + op
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+c.key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error contains the URL only, which carries no key.
		return fmt.Errorf("nordname %s %s: %w", method, op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("nordname %s %s: reading response: %w", method, op, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{Method: method, Operation: op, Status: resp.StatusCode, Detail: detail(body, c.key)}
	}
	if out == nil || len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("nordname %s %s: decoding response: %w", method, op, err)
	}
	return nil
}

// detail shortens an error body and removes the key in case the API echoes it.
func detail(body []byte, key string) string {
	var e struct {
		Detail string `json:"detail"`
	}
	s := strings.TrimSpace(string(body))
	if json.Unmarshal(body, &e) == nil && e.Detail != "" {
		s = e.Detail
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return strings.ReplaceAll(s, key, "<redacted>")
}

// Zone returns every record of the zone, NS and SOA included.
func (c *Client) Zone(ctx context.Context, zone string) ([]Record, error) {
	var recs []Record
	if err := c.call(ctx, http.MethodGet, zone, "get_dns_zone", nil, &recs); err != nil {
		return nil, err
	}
	return recs, nil
}

// Add creates one record. name is relative to the zone ("@" for the apex).
func (c *Client) Add(ctx context.Context, zone, name, rtype string, ttl int64, content string) error {
	q := url.Values{}
	q.Set("name", name)
	q.Set("type", rtype)
	q.Set("ttl", strconv.FormatInt(ttl, 10))
	q.Set("content", content)
	return c.call(ctx, http.MethodPost, zone, "add_dns_record", q, nil)
}

// Delete removes one record by id.
func (c *Client) Delete(ctx context.Context, zone, id string) error {
	q := url.Values{}
	q.Set("id", id)
	return c.call(ctx, http.MethodDelete, zone, "delete_dns_record", q, nil)
}
