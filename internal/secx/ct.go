package secx

import (
	"encoding/json"
	"fmt"
	"github.com/sgnd/toolips/internal/out"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CTEntry is one certificate transparency hit.
type CTEntry struct {
	IssuerName   string   `json:"issuer_name"`
	CommonName   string   `json:"common_name"`
	NameValue    string   `json:"name_value"`
	NotBefore    string   `json:"not_before"`
	NotAfter     string   `json:"not_after"`
	SerialNumber string   `json:"serial_number"`
	DNSNames     []string `json:"dns_names,omitempty"`
}

// CTResult is a CT search response.
type CTResult struct {
	Domain  string    `json:"domain"`
	Count   int       `json:"count"`
	Entries []CTEntry `json:"entries"`
	Source  string    `json:"source"`
	Error   string    `json:"error,omitempty"`
	// Err is the error behind Error, for the caller to class it.
	Err error `json:"-"`
	// Status is the HTTP status of a failed answer, for the caller to class it.
	Status int `json:"-"`
}

func (c CTResult) Text() string {
	if c.Error != "" {
		return "" // the error is printed once, as the error of the run
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %d certificates (%s)\n", c.Domain, c.Count, c.Source)
	limit := len(c.Entries)
	if limit > 20 {
		limit = 20
	}
	for i := 0; i < limit; i++ {
		e := c.Entries[i]
		fmt.Fprintf(&b, "  %s  %s → %s  %s\n",
			out.SafeText(e.CommonName), e.NotBefore, e.NotAfter, out.SafeText(e.IssuerName))
	}
	if len(c.Entries) > limit {
		fmt.Fprintf(&b, "  … and %d more\n", len(c.Entries)-limit)
	}
	return b.String()
}

// crt.sh response shape (subset).
type crtShRow struct {
	IssuerName   string `json:"issuer_name"`
	CommonName   string `json:"common_name"`
	NameValue    string `json:"name_value"`
	NotBefore    string `json:"not_before"`
	NotAfter     string `json:"not_after"`
	SerialNumber string `json:"serial_number"`
}

const defaultCTURL = "https://crt.sh/"

// SearchCT queries a public CT API (crt.sh by default) for domain.
func SearchCT(domain string, client *http.Client, baseURL string) CTResult {
	res := CTResult{Domain: domain, Entries: []CTEntry{}, Source: "crt.sh"}
	if domain == "" {
		res.Error = "domain is required"
		return res
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if baseURL == "" {
		baseURL = defaultCTURL
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	q := u.Query()
	q.Set("q", domain)
	q.Set("output", "json")
	u.RawQuery = q.Encode()

	resp, err := client.Get(u.String())
	if err != nil {
		res.Error, res.Err = err.Error(), err
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		res.Error, res.Err = err.Error(), err
		return res
	}
	if resp.StatusCode >= 400 {
		res.Error, res.Status = fmt.Sprintf("HTTP %d", resp.StatusCode), resp.StatusCode
		return res
	}
	var rows []crtShRow
	if err := json.Unmarshal(body, &rows); err != nil {
		res.Error = "decode: " + err.Error()
		return res
	}
	seen := map[string]bool{}
	for _, row := range rows {
		key := row.SerialNumber + "|" + row.CommonName
		if seen[key] {
			continue
		}
		seen[key] = true
		names := splitNames(row.NameValue)
		res.Entries = append(res.Entries, CTEntry{
			IssuerName:   out.SafeText(row.IssuerName),
			CommonName:   out.SafeText(row.CommonName),
			NameValue:    out.SafeText(row.NameValue),
			NotBefore:    row.NotBefore,
			NotAfter:     row.NotAfter,
			SerialNumber: out.SafeText(row.SerialNumber),
			DNSNames:     names,
		})
	}
	res.Count = len(res.Entries)
	return res
}

func splitNames(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '\n' || r == ','
	})
	var names []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			names = append(names, out.SafeText(p))
		}
	}
	return names
}
