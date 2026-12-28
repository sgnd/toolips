package secx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fetchServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>" + r.UserAgent() + "</title>"))
	})
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/page", http.StatusFound) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://other.invalid/x", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", MaxFetchBody+100)))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func TestFetcherGet(t *testing.T) {
	s := fetchServer(t)
	f := NewFetcher("toolips/test", 0)
	defer f.Close()
	p, err := f.Get(context.Background(), s.URL+"/hop")
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != 200 || string(p.Body) != "<title>toolips/test</title>" || p.FinalURL.Path != "/page" ||
		len(p.Redirects) != 1 || p.Redirects[0].Status != 302 || p.Cut {
		t.Errorf("got %+v", p)
	}
	big, err := f.Get(context.Background(), s.URL+"/big")
	if err != nil || !big.Cut || len(big.Body) != MaxFetchBody {
		t.Errorf("big: %d bytes, cut %t, %v; want %d bytes, cut", len(big.Body), big.Cut, err, MaxFetchBody)
	}
}

func TestFetcherStopsAtOtherHostsAndLoops(t *testing.T) {
	s := fetchServer(t)
	f := NewFetcher("toolips/test", 0)
	defer f.Close()
	_, err := f.Get(context.Background(), s.URL+"/away")
	var other *OtherHostError
	if !errors.As(err, &other) || other.Location != "http://other.invalid/x" {
		t.Errorf("away: %v; want an OtherHostError naming the target", err)
	}
	if _, err := f.Get(context.Background(), s.URL+"/loop"); err == nil || !strings.Contains(err.Error(), "stopped after 4 redirects") {
		t.Errorf("loop: %v", err)
	}
	if _, err := f.Get(context.Background(), "http://other.invalid/"); !errors.As(err, &other) {
		t.Errorf("a later request to another host: %v; want an OtherHostError", err)
	}
	for _, bad := range []string{"ftp://h/x", "file:///etc/hosts"} {
		if _, err := NewFetcher("t", 0).Get(context.Background(), bad); !errors.Is(err, ErrURL) {
			t.Errorf("%s: %v, want ErrURL", bad, err)
		}
	}
}

// A later request of a Fetcher whose first was answered from a public
// address may not reach an internal one.
func TestFetcherLaterRequestChecked(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer s.Close()
	f := NewFetcher("t", 0)
	f.asked = true // as after a first request answered from a public address
	f.host = "127.0.0.1"
	if _, err := f.Get(context.Background(), s.URL+"/"); !ErrNotFollowed(err) {
		t.Errorf("err %v, want a request not followed", err)
	}
	if hits.Load() != 0 {
		t.Errorf("the server got %d requests, want none", hits.Load())
	}
}

// A timeout of 0 is the default of 15 seconds; another is kept.
func TestFetcherTimeout(t *testing.T) {
	for in, want := range map[time.Duration]time.Duration{0: 15 * time.Second, -time.Second: 15 * time.Second, 3 * time.Second: 3 * time.Second} {
		if got := NewFetcher("t", in).c.Timeout; got != want {
			t.Errorf("NewFetcher(%v): timeout %v, want %v", in, got, want)
		}
	}
}

// Four redirects are followed; the fifth stops the request.
func TestFetcherFollowsFourRedirects(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/r/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.PathValue("n"))
		if n == 0 {
			_, _ = w.Write([]byte("end"))
			return
		}
		http.Redirect(w, r, "/r/"+strconv.Itoa(n-1), http.StatusFound)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	f := NewFetcher("t", 0)
	defer f.Close()
	if p, err := f.Get(context.Background(), s.URL+"/r/4"); err != nil || string(p.Body) != "end" || len(p.Redirects) != 4 {
		t.Errorf("four redirects: %v, %d redirects", err, len(p.Redirects))
	}
	if _, err := f.Get(context.Background(), s.URL+"/r/5"); err == nil || !strings.Contains(err.Error(), "stopped after 4 redirects") {
		t.Errorf("five redirects: %v", err)
	}
}

// A body of exactly MaxFetchBody bytes is whole, not cut.
func TestFetcherBodyAtTheCap(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", MaxFetchBody)))
	}))
	t.Cleanup(s.Close)
	f := NewFetcher("t", 0)
	defer f.Close()
	if p, err := f.Get(context.Background(), s.URL+"/"); err != nil || p.Cut || len(p.Body) != MaxFetchBody {
		t.Errorf("%d bytes, cut %t, %v; want %d bytes, not cut", len(p.Body), p.Cut, err, MaxFetchBody)
	}
}
