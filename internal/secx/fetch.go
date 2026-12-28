package secx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"time"
)

// MaxFetchBody is the most bytes of a body a Fetcher reads; the rest is
// left unread and the page is marked cut.
const MaxFetchBody = 8 << 20

// Fetched is one page a Fetcher got: the URL asked, the URL that answered
// after redirects, its status, headers and body.
type Fetched struct {
	URL       string
	FinalURL  *url.URL
	Redirects []HTTPRedirect
	Status    int
	Header    http.Header
	Body      []byte
	// Cut means Body holds only the first MaxFetchBody bytes.
	Cut     bool
	Elapsed time.Duration
}

// Fetcher gets pages of the site the person names, with the limits of
// ShowHTTP: only http and https, up to maxRedirects redirects, a timeout
// for each request, HTTP_PROXY and HTTPS_PROXY. One Fetcher serves one
// goroutine.
//
// A redirect is followed only on the host of the first URL (http to https
// included); one to another host stops the request with an
// OtherHostError, which names the target.
//
// The first request may go to any address: the person named it. Every
// redirect, and every later request of the same Fetcher, connects to an
// internal address only when the first request was answered from one, as a
// redirect of ShowHTTP does.
type Fetcher struct {
	g     *redirectGuard
	c     *http.Client
	agent string
	asked bool
	chain []HTTPRedirect // the redirects of the request in flight
	host  string         // the host of the first URL, in hostPortKey's spelling of the name
}

// OtherHostError is a redirect to another host than the one named.
type OtherHostError struct{ Location string }

func (e *OtherHostError) Error() string {
	return "not following a redirect to another host: " + e.Location
}

// NewFetcher is a Fetcher whose requests send agent as their User-Agent
// and each have timeout (0 means httpTimeout).
func NewFetcher(agent string, timeout time.Duration) *Fetcher {
	if timeout <= 0 {
		timeout = httpTimeout
	}
	f := &Fetcher{g: &redirectGuard{proxy: http.ProxyFromEnvironment}, agent: agent}
	f.c = &http.Client{
		Timeout:   timeout,
		Transport: httpTransport(f.g),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if !sameHost(req.URL.Hostname(), f.host) {
				return &OtherHostError{Location: WithoutUserinfo(req.URL.String())}
			}
			if err := f.g.redirectTo(req.URL); err != nil {
				return err
			}
			f.chain = append(f.chain, HTTPRedirect{Status: req.Response.StatusCode, Location: WithoutUserinfo(req.URL.String())})
			return nil
		},
	}
	return f
}

// Close drops the idle connections of f.
func (f *Fetcher) Close() { f.c.CloseIdleConnections() }

// Get fetches rawURL with a GET. A URL without a scheme gets https://. An
// error names no user name or password of the URL.
func (f *Fetcher) Get(ctx context.Context, rawURL string) (Fetched, error) {
	u, err := HTTPURL(rawURL)
	res := Fetched{URL: WithoutUserinfo(u), Redirects: []HTTPRedirect{}}
	if err != nil {
		return res, err
	}
	pu, err := url.Parse(u)
	if err != nil {
		return res, ErrURLUnreadable
	}
	if f.asked {
		// A later request is checked as a redirect is.
		if !sameHost(pu.Hostname(), f.host) {
			return res, &OtherHostError{Location: res.URL}
		}
		if err := f.g.redirectTo(pu); err != nil {
			return res, err
		}
	} else {
		f.host = pu.Hostname()
	}
	f.asked = true
	f.chain = nil
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: f.g.gotConn})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return res, hideUserinfo(err)
	}
	req.Header.Set("User-Agent", f.agent)
	start := time.Now()
	resp, err := f.c.Do(req)
	res.Redirects = append(res.Redirects, f.chain...)
	if err != nil {
		return res, hideUserinfo(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxFetchBody+1))
	if err != nil {
		return res, hideUserinfo(err)
	}
	if len(body) > MaxFetchBody {
		body, res.Cut = body[:MaxFetchBody], true
	}
	res.Elapsed = time.Since(start)
	res.FinalURL = resp.Request.URL
	res.Status = resp.StatusCode
	res.Header = resp.Header
	res.Body = body
	return res, nil
}

// sameHost says whether two host names (or address literals) name the
// same host: case and a dot at the end do not count.
func sameHost(a, b string) bool {
	return hostPortKey(a, "0") == hostPortKey(b, "0")
}

// ErrNotFollowed reports whether err is a redirect or a later request that
// was not followed because it led to an internal address or a proxy.
func ErrNotFollowed(err error) bool {
	return errors.Is(err, errRedirectInside) || errors.Is(err, errRedirectToProxy)
}
