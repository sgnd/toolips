package enginex

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// zipOf is a zip archive holding the files named in files.
func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// serve starts a TLS server whose handler is h, points Transport at it and
// Root at a new folder, and returns a build for this system at path /a.zip.
func serve(t *testing.T, h http.Handler, body []byte) (Engine, Build, string) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	oldT, oldR := Transport, Root
	t.Cleanup(func() { Transport, Root = oldT, oldR })
	Transport = srv.Client().Transport
	root := t.TempDir()
	Root = func() (string, error) { return root, nil }
	b := Build{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: srv.URL + "/a.zip", Size: int64(len(body)), SHA256: sum(body), Member: "bin/tool"}
	return Engine{Name: "tool", Version: "1", Program: "tool", Builds: []Build{b}}, b, root
}

func fixed(body []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) })
}

func TestInstallWritesTheVerifiedProgram(t *testing.T) {
	body := zipOf(t, map[string]string{"bin/tool": "#!/bin/sh\n", "README": "x"})
	e, b, root := serve(t, fixed(body), body)
	got, err := Install(context.Background(), e, b)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "tool", e.FileName()); got != want {
		t.Fatalf("installed at %s, want %s", got, want)
	}
	if b, _ := os.ReadFile(got); string(b) != "#!/bin/sh\n" {
		t.Fatalf("program holds %q", b)
	}
	if st, _ := os.Stat(got); runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v, want 0700", st.Mode().Perm())
	}
	ents, _ := os.ReadDir(root)
	if len(ents) != 1 {
		t.Fatalf("root holds %d entries, want only the engine folder", len(ents))
	}
	if Installed(e) != got {
		t.Fatalf("Installed = %q", Installed(e))
	}
	// A second install replaces the first.
	if _, err := Install(context.Background(), e, b); err != nil {
		t.Fatal(err)
	}
	if ok, err := Remove(e); !ok || err != nil || Installed(e) != "" {
		t.Fatalf("Remove = %v, %v", ok, err)
	}
}

// noTrace says nothing was installed and no staging folder is left.
func noTrace(t *testing.T, root string) {
	t.Helper()
	ents, _ := os.ReadDir(root)
	for _, e := range ents {
		t.Errorf("left behind: %s", e.Name())
	}
}

func TestInstallRefusesATamperedDownload(t *testing.T) {
	good := zipOf(t, map[string]string{"bin/tool": "ok"})
	cases := []struct {
		name string
		body []byte // what the server sends
		edit func(*Build)
		want error
	}{
		{"wrong hash", good, func(b *Build) { b.SHA256 = strings.Repeat("0", 64) }, ErrChecksum},
		{"larger than pinned", append(append([]byte{}, good...), 0), nil, ErrSize},
		{"smaller than pinned", good[:len(good)-1], nil, ErrSize},
		{"path escape", zipOf(t, map[string]string{"bin/tool": "ok", "../evil": "x"}), nil, ErrArchive},
		{"absolute path", zipOf(t, map[string]string{"bin/tool": "ok", "/etc/x": "x"}), nil, ErrArchive},
		{"member missing", zipOf(t, map[string]string{"bin/other": "ok"}), nil, ErrArchive},
		{"not a zip", []byte("plain text"), nil, ErrArchive},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pinned := c.body
			if c.want == ErrSize {
				pinned = good
			}
			e, b, root := serve(t, fixed(c.body), pinned)
			if c.edit != nil {
				c.edit(&b)
			}
			_, err := Install(context.Background(), e, b)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			noTrace(t, root)
		})
	}
}

func TestInstallFollowsOnlyAllowedRedirects(t *testing.T) {
	body := zipOf(t, map[string]string{"bin/tool": "ok"})
	mux := http.NewServeMux()
	mux.HandleFunc("/a.zip", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
	})
	mux.HandleFunc("/b.zip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) })
	e, b, root := serve(t, mux, body)
	base := strings.TrimSuffix(b.URL, "/a.zip")
	for _, c := range []struct {
		to   string
		want error
	}{
		{"https://other.example/b.zip", ErrRedirect},
		{strings.Replace(base, "https", "http", 1) + "/b.zip", ErrRedirect},
		{base + "/b.zip", nil},
	} {
		bb := b
		bb.URL = b.URL + "?to=" + c.to
		_, err := Install(context.Background(), e, bb)
		if !errors.Is(err, c.want) {
			t.Errorf("redirect to %s: err = %v, want %v", c.to, err, c.want)
		}
		if c.want != nil {
			noTrace(t, root)
		}
	}
}

func TestInstallRefusesTooManyRedirectsAndBadAnswers(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a.zip", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/a.zip", http.StatusFound) })
	mux.HandleFunc("/gone.zip", http.NotFound)
	e, b, root := serve(t, mux, []byte("x"))
	if _, err := Install(context.Background(), e, b); !errors.Is(err, ErrRedirect) {
		t.Errorf("redirect loop: err = %v", err)
	}
	b.URL = strings.Replace(b.URL, "a.zip", "gone.zip", 1)
	var he *HTTPError
	if _, err := Install(context.Background(), e, b); !errors.As(err, &he) || he.Status != 404 {
		t.Errorf("404: err = %v", err)
	}
	b.URL = strings.Replace(b.URL, "https", "http", 1)
	if _, err := Install(context.Background(), e, b); !errors.Is(err, ErrRedirect) {
		t.Errorf("http address: err = %v", err)
	}
	noTrace(t, root)
}

func TestFindPrefersTheMachinesOwn(t *testing.T) {
	root := t.TempDir()
	oldR, oldL := Root, lookPath
	t.Cleanup(func() { Root, lookPath = oldR, oldL })
	Root = func() (string, error) { return root, nil }
	e := Engine{Name: "tool", Program: "tool"}
	lookPath = func(string) (string, error) { return "", errors.New("none") }
	if p, from := Find(e); p != "" || from != "" {
		t.Fatalf("Find on an empty machine = %q, %q", p, from)
	}
	p := filepath.Join(root, "tool", e.FileName())
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte("x"), 0o700)
	if got, from := Find(e); got != p || from != "installed" {
		t.Fatalf("Find = %q, %q", got, from)
	}
	lookPath = func(string) (string, error) { return "/usr/bin/tool", nil }
	if _, from := Find(e); from != "path" {
		t.Fatalf("Find from %q, want path", from)
	}
}

func TestCatalogueIsPinned(t *testing.T) {
	for _, e := range Catalogue {
		for _, b := range e.Builds {
			if !strings.HasPrefix(b.URL, "https://") || len(b.SHA256) != 64 || b.Size <= 0 || !safeMember(b.Member) {
				t.Errorf("%s %s/%s is not pinned: %+v", e.Name, b.OS, b.Arch, b)
			}
		}
	}
}
