package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// HTTP client for the Stamhoofd API.

type client struct {
	baseURL string
	apiKey  string
	version string
	http    *http.Client
	delay   time.Duration
}

// paramString turns a raw JSON value into a query parameter value. Strings
// are unquoted, objects are passed as compact JSON, null becomes "".
func paramString(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(raw, &str); err == nil {
			return str
		}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err == nil {
		return buf.String()
	}
	return s
}

// setIfNotEmpty sets a query parameter only when it has a value.
func setIfNotEmpty(q url.Values, key, value string) {
	if strings.TrimSpace(value) != "" {
		q.Set(key, value)
	}
}

func (c *client) get(path string, q url.Values) ([]byte, error) {
	u := fmt.Sprintf("%s/%s%s?%s", c.baseURL, c.version, path, q.Encode())

	for attempt := 0; attempt < 6; attempt++ {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
		req.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if rerr != nil {
			return nil, rerr
		}

		switch {
		case resp.StatusCode == http.StatusOK:
			return body, nil
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			wait := time.Duration(attempt+1) * 5 * time.Second
			if ra, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && ra > 0 {
				wait = time.Duration(ra) * time.Second
			}
			fmt.Fprintf(os.Stderr, "HTTP %d, retrying in %s...\n", resp.StatusCode, wait)
			time.Sleep(wait)
		default:
			return nil, fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, path, strings.TrimSpace(string(body)))
		}
	}
	return nil, errors.New("giving up after repeated rate-limit/server errors")
}

// periodOf digs the current registration period id out of an organization
// object ({"period":{"period":{"id":...}}}). Any other shape yields "".
func periodOf(org json.RawMessage) string {
	var o struct {
		Period struct {
			Period struct {
				ID string `json:"id"`
			} `json:"period"`
		} `json:"period"`
	}
	if json.Unmarshal(org, &o) != nil {
		return ""
	}
	return o.Period.Period.ID
}

// extractMembers handles both shapes the members endpoint may return:
// results = { members: [...], organizations: [...] }  (MembersBlob)
// results = [ ... ]
// It also returns the organization's current period id when the blob has it.
func extractMembers(raw json.RawMessage) ([]member, string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, "", nil
	}
	if trimmed[0] == '[' {
		var ms []member
		return ms, "", json.Unmarshal(trimmed, &ms)
	}
	var blob struct {
		Members       []member          `json:"members"`
		Organizations []json.RawMessage `json:"organizations"`
	}
	if err := json.Unmarshal(trimmed, &blob); err != nil {
		return nil, "", err
	}
	period := ""
	for _, o := range blob.Organizations {
		if period = periodOf(o); period != "" {
			break
		}
	}
	return blob.Members, period, nil
}

// fetchAllMembers walks through all pages using the "next" cursor returned
// by the API, as described in the Stamhoofd API docs.
func (c *client) fetchAllMembers(filter string, limit int) ([]member, string, error) {
	var all []member
	currentPeriod := ""

	q := url.Values{}
	setIfNotEmpty(q, "filter", filter) // the API rejects an empty filter: it must be valid JSON or absent
	q.Set("search", "")
	q.Set("sort", "id ASC")
	q.Set("limit", strconv.Itoa(limit))

	for page := 1; ; page++ {
		body, err := c.get("/members", q)
		if err != nil {
			return nil, "", err
		}

		var pr pageResponse
		if err := json.Unmarshal(body, &pr); err != nil {
			return nil, "", fmt.Errorf("decoding response: %w", err)
		}
		ms, period, err := extractMembers(pr.Results)
		if err != nil {
			return nil, "", fmt.Errorf("decoding members: %w", err)
		}
		if currentPeriod == "" {
			currentPeriod = period
		}
		all = append(all, ms...)
		fmt.Fprintf(os.Stderr, "page %d: +%d members (total %d)\n", page, len(ms), len(all))

		if pr.Next == nil {
			return all, currentPeriod, nil
		}

		// Build the next request from the "next" object.
		q = url.Values{}
		setIfNotEmpty(q, "filter", paramString(pr.Next.Filter))
		setIfNotEmpty(q, "pageFilter", paramString(pr.Next.PageFilter))
		q.Set("sort", paramString(pr.Next.Sort))
		q.Set("search", paramString(pr.Next.Search))
		lim := pr.Next.Limit
		if lim == 0 {
			lim = limit
		}
		q.Set("limit", strconv.Itoa(lim))

		time.Sleep(c.delay) // stay well within the documented rate limits
	}
}
