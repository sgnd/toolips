package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestKindOf(t *testing.T) {
	for _, tc := range []struct {
		head, kind string
	}{
		{"%PDF-1.7\n", "pdf"},
		{"\x89PNG\r\n\x1a\nxxxx", "png"},
		{"\xff\xd8\xff\xe0", "jpeg"},
		{"RIFF\x00\x00\x00\x00WEBPVP8 ", "webp"},
		{"PK\x03\x04" + string(make([]byte, 26)) + "[Content_Types].xml", "office"},
		{"PK\x03\x04" + string(make([]byte, 26)) + "mimetypeapplication/epub+zip", "epub"},
		{"PK\x03\x04abc", "zip"},
		{"\x1f\x8b\x08", "gzip"},
		{"\x7fELF\x02", "elf"},
		{"\xcf\xfa\xed\xfe", "mach-o"},
		{"age-encryption.org/v1\n-> mlkem768x25519", "age"},
		{"\x00\x00\x00\x18ftypisom", "mp4"},
		{"hello, plain words\n", "text"},
		{"<!DOCTYPE html><html>", "html"},
		{"\x00\x01\x02\x03\xfe", "data"},
		{"", "empty"},
		{"BMW 3 series, notes\n", "text"},
		{"MZ is a motorbike maker\n", "text"},
		{"BM" + "\x46\x00\x00\x00" + "\x00\x00\x00\x00" + "\x36\x00\x00\x00" + "\x28\x00\x00\x00", "bmp"},
		{pe(), "exe"},
	} {
		if got := kindOf([]byte(tc.head)).Name; got != tc.kind {
			t.Errorf("%q: %s, want %s", tc.head, got, tc.kind)
		}
	}
}

// A name is never the judge: a PNG named .txt is a PNG.
func TestKindOfIgnoresTheName(t *testing.T) {
	p := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(p, []byte("\x89PNG\r\n\x1a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if k, err := KindOf(p); err != nil || k.Name != "png" || k.MIME != "image/png" {
		t.Fatalf("%v %v", k, err)
	}
}

func TestMoveNeverReplaces(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	if err := os.WriteFile(a, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Move(a, b); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("onto a file: %v", err)
	}
	if got, _ := os.ReadFile(b); string(got) != "b" {
		t.Fatalf("b was replaced: %q", got)
	}
	if err := os.Mkdir(filepath.Join(d, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Move(a, filepath.Join(d, "dir")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("onto a folder: %v", err)
	}
	c := filepath.Join(d, "c")
	if err := Move(a, c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a); !os.IsNotExist(err) {
		t.Fatal("a is still there")
	}
	if err := Move(filepath.Join(d, "dir"), filepath.Join(d, "dir2")); err != nil {
		t.Fatalf("a folder: %v", err)
	}
}

// pe is the head of a PE file: MZ, e_lfanew 0x80, "PE\0\0" there.
func pe() string {
	h := make([]byte, 0x90)
	copy(h, "MZ")
	h[0x3c] = 0x80
	copy(h[0x80:], "PE\x00\x00")
	return string(h)
}
