package enginex

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sgnd/toolips/internal/filex"
)

// maxRedirects is the most redirects a download follows, as secx does.
const maxRedirects = 4

// maxProgram is the most bytes the unpacked program may have.
const maxProgram = 1 << 30

// downloadTimeout bounds the whole download.
const downloadTimeout = 30 * time.Minute

var (
	// ErrSize is an archive whose length is not the pinned size.
	ErrSize = errors.New("the download is not the size pinned in Toolips")
	// ErrChecksum is an archive whose SHA-256 is not the pinned one.
	ErrChecksum = errors.New("the download does not match the SHA-256 pinned in Toolips")
	// ErrArchive is an archive that cannot be unpacked safely.
	ErrArchive = errors.New("the archive cannot be unpacked safely")
	// ErrRedirect is a redirect off https or to a host the build does not name.
	ErrRedirect = errors.New("not following the redirect")
)

// HTTPError is an answer other than 200 OK.
type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("the server answered %d", e.Status) }

// Transport carries the downloads. Tests replace it; nil is the default
// transport with HTTP_PROXY and HTTPS_PROXY.
var Transport http.RoundTripper

// client fetches the archive of b: https only, at most maxRedirects
// redirects, each to https and to the host of b.URL or one of b.Hosts.
func client(b Build) (*http.Client, error) {
	u, err := url.Parse(b.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("%w: the pinned address is not https", ErrRedirect)
	}
	hosts := append([]string{u.Hostname()}, b.Hosts...)
	t := Transport
	if t == nil {
		t = &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 15 * time.Second,
		}
	}
	return &http.Client{
		Timeout:   downloadTimeout,
		Transport: t,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("%w: more than %d redirects", ErrRedirect, maxRedirects)
			}
			if req.URL.Scheme != "https" || !slices.Contains(hosts, strings.ToLower(req.URL.Hostname())) {
				return fmt.Errorf("%w to %s", ErrRedirect, req.URL.Redacted())
			}
			return nil
		},
	}, nil
}

// Install downloads the archive of b, checks its size and SHA-256, unpacks
// the program of e into a new folder and only then moves that folder to
// Root()/e.Name, replacing an older one. It returns the program's path.
// Every file is written inside a staging folder in Root() first, so a
// download that fails or is stopped leaves nothing behind.
func Install(ctx context.Context, e Engine, b Build) (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	final := filepath.Join(root, e.Name)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	if err := checkRoot(root, e); err != nil {
		return "", err
	}
	stage, drop, err := filex.Scratch(final)
	if err != nil {
		return "", err
	}
	defer drop()
	archive := filepath.Join(stage, "archive")
	if err := download(ctx, b, archive); err != nil {
		return "", err
	}
	dir := filepath.Join(stage, e.Name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	// The checksum held: only now is anything unpacked or made runnable.
	switch b.Format {
	case "dmg":
		err = unpackDMG(ctx, archive, b.Member, dir)
	case "debs":
		err = unpackDebs(archive, b.Member, dir)
	default:
		prog := filepath.Join(dir, e.FileName())
		if err = unpack(archive, b.Member, prog); err == nil {
			err = os.Chmod(prog, 0o700)
		}
	}
	if err != nil {
		return "", err
	}
	if err := replaceDir(dir, final, stage); err != nil {
		return "", err
	}
	return filepath.Join(final, e.RunPath()), nil
}

// maxAttempts is how many times a download is tried when its connection
// breaks; each later try asks for the rest of the file where the server
// allows it.
const maxAttempts = 4

// RetryDelay is the wait before the second try; it grows with each try.
// Tests set it to 0.
var RetryDelay = time.Second

// ErrNetwork is a connection that broke while the archive was read.
var ErrNetwork = errors.New("the connection broke during the download")

// netReader marks an error of reading the body as ErrNetwork, so it is
// told apart from an error of writing the file.
type netReader struct{ r io.Reader }

func (n netReader) Read(p []byte) (int, error) {
	k, err := n.r.Read(p)
	if err != nil && err != io.EOF {
		err = fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	return k, err
}

// retryable says whether a try that failed with err may be tried again.
func retryable(err error) bool {
	var ue *url.Error
	return errors.Is(err, ErrNetwork) || (errors.As(err, &ue) && !errors.Is(err, ErrRedirect))
}

// download writes the archive of b to dst and checks it. A broken
// connection is tried again up to maxAttempts times, from the bytes
// already written when the server answers a Range request, else from the
// start. Never more than b.Size bytes are kept, and the whole file must
// have the pinned length and SHA-256.
func download(ctx context.Context, b Build, dst string) error {
	c, err := client(b)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	var n int64
	for attempt := 1; ; attempt++ {
		n, err = fetch(ctx, c, b, f, n)
		if err == nil || !retryable(err) || attempt == maxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(RetryDelay * time.Duration(attempt)):
		}
	}
	if err != nil {
		return err
	}
	if n != b.Size {
		return ErrSize
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, b.Size+1)); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(b.SHA256) {
		return ErrChecksum
	}
	return nil
}

// fetch makes one try: it asks for the bytes from have on and appends
// them to f, or writes f again from the start when the server sends the
// whole file. It returns how many bytes f holds.
func fetch(ctx context.Context, c *http.Client, b Build, f *os.File, have int64) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.URL, nil)
	if err != nil {
		return have, err
	}
	req.Header.Set("User-Agent", "toolips")
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := c.Do(req)
	if err != nil {
		return have, err
	}
	defer resp.Body.Close()
	switch {
	case have > 0 && resp.StatusCode == http.StatusPartialContent && strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have)):
	case resp.StatusCode == http.StatusOK:
		if err := f.Truncate(0); err != nil {
			return 0, err
		}
		have = 0
	default:
		return have, &HTTPError{Status: resp.StatusCode}
	}
	if resp.ContentLength > b.Size-have {
		return have, ErrSize
	}
	if _, err := f.Seek(have, io.SeekStart); err != nil {
		return have, err
	}
	k, err := io.Copy(f, io.LimitReader(netReader{resp.Body}, b.Size-have+1))
	have += k
	if err == nil && have > b.Size {
		return have, ErrSize
	}
	if err == nil && have < b.Size {
		// The answer ended whole but short: the file is not the pinned one.
		return have, ErrSize
	}
	return have, err
}

// safeMember says whether name, a path inside a zip archive, stays inside
// the folder it is unpacked into.
func safeMember(name string) bool {
	if name == "" || strings.Contains(name, `\`) || strings.Contains(name, ":") || strings.HasPrefix(name, "/") {
		return false
	}
	clean := path.Clean(name)
	return clean != ".." && !strings.HasPrefix(clean, "../")
}

// unpack writes the regular file member of the zip archive to dst. It
// refuses the whole archive when any of its paths would leave the folder.
func unpack(archive, member, dst string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrArchive, err)
	}
	defer z.Close()
	var found *zip.File
	for _, f := range z.File {
		if !safeMember(f.Name) {
			return fmt.Errorf("%w: the path %q leaves its folder", ErrArchive, f.Name)
		}
		if f.Name == member {
			found = f
		}
	}
	if found == nil || !found.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not in it as a file", ErrArchive, member)
	}
	if found.UncompressedSize64 > maxProgram {
		return fmt.Errorf("%w: %s is too large", ErrArchive, member)
	}
	r, err := found.Open()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrArchive, err)
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(r, maxProgram+1))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxProgram {
		err = fmt.Errorf("%w: %s is too large", ErrArchive, member)
	}
	return err
}

// replaceDir moves dir to final. An older final is first moved into stage,
// which the caller removes.
func replaceDir(dir, final, stage string) error {
	if st, err := os.Lstat(final); err == nil {
		if !st.IsDir() {
			return errors.New(final + " is not a folder; remove it by hand")
		}
		if err := os.Rename(final, filepath.Join(stage, "old")); err != nil {
			return err
		}
	}
	return os.Rename(dir, final)
}
