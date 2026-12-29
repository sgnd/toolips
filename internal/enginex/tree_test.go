package enginex

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type entry struct {
	name, body, link string
	kind             byte
	mode             int64
}

func tarOf(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.kind, Mode: e.mode, Linkname: e.link, Size: int64(len(e.body))}
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag != tar.TypeReg {
			h.Size = 0
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			_, _ = w.Write([]byte(e.body))
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnpackTarKeepsEverythingInside(t *testing.T) {
	good := []entry{
		{name: "./opt/lo/", kind: tar.TypeDir},
		{name: "./opt/lo/program/soffice", body: "#!/bin/sh\n", mode: 0o755},
		{name: "./opt/lo/share/a.txt", body: "a", mode: 0o644},
		{name: "./opt/lo/program/link", kind: tar.TypeSymlink, link: "../share/a.txt"},
		{name: "./usr/bin/other", body: "skipped"},
		{name: "opt/lo/../../y", body: "skipped: outside the prefix once cleaned"},
	}
	dir := t.TempDir()
	budget := int64(maxTree)
	if err := unpackTar(bytes.NewReader(tarOf(t, good)), "opt/lo/", dir, &budget); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "opt/lo/program/soffice"))
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o700) {
		t.Fatalf("soffice: %v %v", st, err)
	}
	if st, _ := os.Stat(filepath.Join(dir, "opt/lo/share/a.txt")); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("a.txt mode %v", st.Mode())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "opt/lo/program/link")); string(b) != "a" {
		t.Errorf("link reads %q", b)
	}
	if _, err := os.Lstat(filepath.Join(dir, "y")); err == nil {
		t.Error("a path that leaves the prefix was written")
	}
	if _, err := os.Lstat(filepath.Join(dir, "usr")); err == nil {
		t.Error("a path outside the prefix was written")
	}

	for name, bad := range map[string][]entry{
		"dot-dot":       {{name: "opt/lo/../../../x", body: "x"}},
		"absolute":      {{name: "/opt/lo/x", body: "x"}},
		"link out":      {{name: "opt/lo/l", kind: tar.TypeSymlink, link: "../../../etc"}},
		"absolute link": {{name: "opt/lo/l", kind: tar.TypeSymlink, link: "/etc/passwd"}},
		"through link": {{name: "opt/lo/d", kind: tar.TypeSymlink, link: "."},
			{name: "opt/lo/d/x", body: "x"}},
		"hard link": {{name: "opt/lo/a", body: "a"}, {name: "opt/lo/h", kind: tar.TypeLink, link: "opt/lo/a"}},
		"device":    {{name: "opt/lo/c", kind: tar.TypeChar}},
	} {
		budget := int64(maxTree)
		err := unpackTar(bytes.NewReader(tarOf(t, bad)), "opt/lo/", t.TempDir(), &budget)
		if !errors.Is(err, ErrArchive) {
			t.Errorf("%s: %v, want ErrArchive", name, err)
		}
	}
	small := int64(3)
	err = unpackTar(bytes.NewReader(tarOf(t, []entry{{name: "opt/lo/big", body: "four"}})), "opt/lo/", t.TempDir(), &small)
	if !errors.Is(err, ErrArchive) {
		t.Errorf("over the budget: %v", err)
	}
}

// debOf is a Debian package whose data.tar.xz holds entries; it needs xz.
func debOf(t *testing.T, xz string, entries []entry) []byte {
	t.Helper()
	c := exec.Command(xz, "-zc")
	c.Stdin = bytes.NewReader(tarOf(t, entries))
	data, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	member := func(name string, body []byte) {
		fmt.Fprintf(&b, "%-16s%-12s%-6s%-6s%-8s%-10d`\n", name, "0", "0", "0", "100644", len(body))
		b.Write(body)
		if len(body)%2 == 1 {
			b.WriteByte('\n')
		}
	}
	member("debian-binary", []byte("2.0\n"))
	member("control.tar.xz", []byte("odd"))
	member("data.tar.xz", data)
	return b.Bytes()
}

func TestInstallTakesFilesFromDebianPackages(t *testing.T) {
	xz, err := exec.LookPath("xz")
	if err != nil {
		t.Skip("no xz")
	}
	deb := debOf(t, xz, []entry{
		{name: "./opt/lo/program/soffice", body: "#!/bin/sh\necho LibreOffice\n", mode: 0o755},
		{name: "./usr/share/x", body: "x"},
	})
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write(tarOf(t, []entry{
		{name: "LO_deb/readmes/README", body: "r"},
		{name: "LO_deb/DEBS/lo-core.deb", body: string(deb)},
	}))
	_ = zw.Close()
	body := gz.Bytes()
	e, b, root := serve(t, fixed(body), body)
	b.Format, b.Member, b.Run = "debs", "opt/lo/", "opt/lo/program/soffice"
	e.Builds = []Build{b}
	got, err := Install(context.Background(), e, b)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "tool", "opt", "lo", "program", "soffice"); got != want {
		t.Fatalf("installed at %s, want %s", got, want)
	}
	if p, _ := Installed(e); p != got {
		t.Errorf("Installed is %q", p)
	}
	if _, err := os.Stat(filepath.Join(root, "tool", "usr")); err == nil {
		t.Error("files outside the prefix were taken")
	}

	// Without xz nothing is written.
	old := lookPath
	t.Cleanup(func() { lookPath = old })
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	_, _ = Remove(e)
	if _, err := Install(context.Background(), e, b); !errors.Is(err, ErrNeedsXZ) {
		t.Errorf("no xz: %v", err)
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Errorf("no xz left %d entries", len(ents))
	}
}

func TestUnpackDebsRefusesAnArchiveWithoutPackages(t *testing.T) {
	xz, err := exec.LookPath("xz")
	if err != nil {
		t.Skip("no xz")
	}
	_ = xz
	dir := t.TempDir()
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write(tarOf(t, []entry{{name: "x/DEBS/notes.txt", body: "x"}}))
	_ = zw.Close()
	a := filepath.Join(dir, "a.tar.gz")
	_ = os.WriteFile(a, gz.Bytes(), 0o600)
	if err := unpackDebs(a, "opt/", filepath.Join(dir, "out")); !errors.Is(err, ErrArchive) {
		t.Errorf("%v, want ErrArchive", err)
	}
	notDeb := filepath.Join(dir, "b.tar.gz")
	gz.Reset()
	zw = gzip.NewWriter(&gz)
	_, _ = zw.Write(tarOf(t, []entry{{name: "x/DEBS/a.deb", body: "not an ar archive"}}))
	_ = zw.Close()
	_ = os.WriteFile(notDeb, gz.Bytes(), 0o600)
	if err := unpackDebs(notDeb, "opt/", filepath.Join(dir, "out")); !errors.Is(err, ErrArchive) || !strings.Contains(err.Error(), "a.deb") {
		t.Errorf("%v, want ErrArchive naming a.deb", err)
	}
}

func TestInstallCopiesTheAppOutOfADiskImage(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("disk images are macOS only")
	}
	src := t.TempDir()
	app := filepath.Join(src, "Tool.app", "Contents", "MacOS")
	_ = os.MkdirAll(app, 0o755)
	_ = os.WriteFile(filepath.Join(app, "soffice"), []byte("#!/bin/sh\n"), 0o755)
	img := filepath.Join(t.TempDir(), "t.dmg")
	if out, err := exec.Command(hdiutil, "create", "-quiet", "-fs", "HFS+", "-srcfolder", src, "-format", "UDZO", img).CombinedOutput(); err != nil {
		t.Skipf("hdiutil create: %v %s", err, out)
	}
	body, _ := os.ReadFile(img)
	e, b, root := serve(t, fixed(body), body)
	b.Format, b.Member, b.Run = "dmg", "Tool.app", "Tool.app/Contents/MacOS/soffice"
	e.Builds = []Build{b}
	got, err := Install(context.Background(), e, b)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "tool", "Tool.app", "Contents", "MacOS", "soffice"); got != want {
		t.Fatalf("installed at %s, want %s", got, want)
	}
	if st, err := os.Stat(got); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("program: %v %v", st, err)
	}
	// The image is unmounted again: nothing is left under /Volumes for it,
	// and the staging folder (with its mount point) is gone.
	if ents, _ := os.ReadDir(root); len(ents) != 1 {
		t.Errorf("root holds %d entries", len(ents))
	}
	b.Member = "Missing.app"
	if _, err := Install(context.Background(), e, b); !errors.Is(err, ErrArchive) {
		t.Errorf("missing app: %v", err)
	}
	b.Member = "../x"
	if _, err := Install(context.Background(), e, b); !errors.Is(err, ErrArchive) {
		t.Errorf("bad member: %v", err)
	}
}

// fakeHdiutil replaces hdiutil with a script that logs its arguments and
// "mounts" by making the app folder in the mount point.
func fakeHdiutil(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake hdiutil is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$1 $*\" >> " + log + "\n"
	p := filepath.Join(dir, "hdiutil")
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	old := hdiutil
	t.Cleanup(func() { hdiutil = old })
	hdiutil = p
	return log
}

func TestDiskImageIsDetachedOnEveryEnd(t *testing.T) {
	log := fakeHdiutil(t)
	stage := t.TempDir()
	archive := filepath.Join(stage, "archive")
	_ = os.WriteFile(archive, []byte("x"), 0o600)
	// The app is not in the image: an error after attach still detaches.
	if err := unpackDMG(context.Background(), archive, "Missing.app", filepath.Join(stage, "out")); !errors.Is(err, ErrArchive) {
		t.Fatalf("missing app: %v", err)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "attach ") || !strings.Contains(string(b), "detach detach -quiet "+filepath.Join(stage, "mount")) {
		t.Errorf("hdiutil calls:\n%s", b)
	}
	if len(mounts.m) != 0 {
		t.Errorf("mounts left noted: %v", mounts.m)
	}
	// A signal: Unmount detaches what an install still holds.
	_ = os.Remove(log)
	mounts.add("/stage/mount")
	Unmount()
	b, _ = os.ReadFile(log)
	if string(b) != "detach detach -quiet /stage/mount\n" || len(mounts.m) != 0 {
		t.Errorf("Unmount: %q, left %v", b, mounts.m)
	}
	Unmount() // nothing left: no call
	if b2, _ := os.ReadFile(log); string(b2) != string(b) {
		t.Errorf("second Unmount called hdiutil: %q", b2)
	}
}

func TestSkippedEntriesCountAgainstTheBudget(t *testing.T) {
	small := int64(4096)
	big := strings.Repeat("x", 8192)
	err := unpackTar(bytes.NewReader(tarOf(t, []entry{{name: "usr/share/big", body: big}, {name: "opt/lo/a", body: "a"}})), "opt/lo/", t.TempDir(), &small)
	if !errors.Is(err, ErrArchive) {
		t.Errorf("a large skipped entry: %v, want ErrArchive", err)
	}
}

func TestXZIsStoppedWhenReadingEnds(t *testing.T) {
	xz, err := exec.LookPath("xz")
	if err != nil {
		t.Skip("no xz")
	}
	c := exec.Command(xz, "-zc")
	c.Stdin = bytes.NewReader(make([]byte, 4*maxTrailing))
	packed, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	// A read that stops with an error: that error, and xz is not drained.
	stop := errors.New("stop")
	if err := unxz(bytes.NewReader(packed), xz, func(io.Reader) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("stopped read: %v", err)
	}
	// A read that ends with more than maxTrailing bytes left: refused.
	err = unxz(bytes.NewReader(packed), xz, func(r io.Reader) error { _, err := io.CopyN(io.Discard, r, 10); return err })
	if !errors.Is(err, ErrArchive) {
		t.Errorf("trailing data: %v, want ErrArchive", err)
	}
	// A little padding after the end is fine.
	c = exec.Command(xz, "-zc")
	c.Stdin = bytes.NewReader(make([]byte, 1024))
	small, _ := c.Output()
	if err := unxz(bytes.NewReader(small), xz, func(io.Reader) error { return nil }); err != nil {
		t.Errorf("padding: %v", err)
	}
}
