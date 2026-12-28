// Package confx reads and writes what Toolips keeps on disk: the saved
// snippets and the settings of `toolips config`. Both live in the folder
// "toolips" inside the user's config folder (os.UserConfigDir). A file is at
// most MaxFile bytes, carries a version, and is written whole or not at all.
package confx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/sgnd/toolips/internal/filex"
)

// Version is the version of the file formats this release reads and
// writes. A file of another version is refused, never guessed at.
const Version = 1

// Limits of a saved file: its size, the steps of a snippet, the arguments
// of a step and the length of one argument, and the length of a name and a
// description.
const (
	MaxFile        = 64 << 10
	MaxSteps       = 50
	MaxArgs        = 100
	MaxArg         = 4096
	MaxName        = 64
	MaxDescription = 500
)

// ErrInvalid is a saved file that cannot be read: not JSON, another
// version, an unknown field or a value out of its limits. Its text says
// which.
var ErrInvalid = errors.New("invalid saved file")

// ErrNotFound is a snippet that is not saved.
var ErrNotFound = errors.New("not found")

type invalid struct{ msg string }

func (e invalid) Error() string        { return e.msg }
func (e invalid) Is(target error) bool { return target == ErrInvalid }

func invalidf(format string, a ...any) error { return invalid{fmt.Sprintf(format, a...)} }

// Dir is the folder of Toolips' own files: "toolips" in the user's config
// folder ($XDG_CONFIG_HOME or ~/.config on Linux, ~/Library/Application
// Support on macOS, %AppData% on Windows).
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "toolips"), nil
}

// CheckName refuses a snippet name that could name another file: empty,
// too long, a path separator, a leading dot or hyphen, or any character
// other than a to z, 0 to 9, hyphen and underscore.
func CheckName(name string) error {
	switch {
	case name == "":
		return errors.New("a snippet name cannot be empty")
	case len(name) > MaxName:
		return fmt.Errorf("a snippet name is at most %d characters", MaxName)
	case strings.ContainsAny(name, `/\`):
		return fmt.Errorf("a snippet name cannot hold a path separator (got %q)", name)
	case name[0] == '-' || name[0] == '.':
		return fmt.Errorf("a snippet name starts with a letter or a digit (got %q)", name)
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return fmt.Errorf("a snippet name holds only a to z, 0 to 9, - and _ (got %q)", name)
		}
	}
	return nil
}

// Snippet is a saved chain of Toolips commands. Each step is the argument
// list of one command, as typed after `toolips`; no shell reads it. Its
// name is the name of its file, so a rename moves the file only.
type Snippet struct {
	Version     int        `json:"version"`
	Name        string     `json:"-"`
	Description string     `json:"description,omitempty"`
	Steps       [][]string `json:"steps"`
}

// Check refuses a snippet outside the format: another version, no steps or too many, an empty step, or an argument that is empty, too
// long, not UTF-8 or holds a control character.
func (s *Snippet) Check() error {
	if s.Version != Version {
		return invalidf("version %d is not read by this release (it reads version %d)", s.Version, Version)
	}
	if len(s.Description) > MaxDescription || !utf8.ValidString(s.Description) || hasControl(s.Description) {
		return invalidf("the description is over %d bytes, or not plain UTF-8 text", MaxDescription)
	}
	if len(s.Steps) == 0 || len(s.Steps) > MaxSteps {
		return invalidf("a snippet has 1 to %d steps (got %d)", MaxSteps, len(s.Steps))
	}
	for i, step := range s.Steps {
		if len(step) == 0 || len(step) > MaxArgs {
			return invalidf("step %d has %d arguments; a step has 1 to %d", i+1, len(step), MaxArgs)
		}
		for _, a := range step {
			if a == "" || len(a) > MaxArg || !utf8.ValidString(a) || hasControl(a) {
				return invalidf("step %d has an argument that is empty, over %d bytes, or not plain UTF-8 text", i+1, MaxArg)
			}
		}
	}
	return nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return true
		}
	}
	return false
}

// ParseSnippet reads one snippet file. It refuses a file over MaxFile, an
// unknown field, more than one JSON value, and every value Check refuses.
func ParseSnippet(b []byte) (*Snippet, error) {
	var s Snippet
	if err := decode(b, &s); err != nil {
		return nil, err
	}
	if err := s.Check(); err != nil {
		return nil, err
	}
	return &s, nil
}

// Settings is the file of `toolips config`: the settings that were set,
// by key. A key that is not set takes its default.
type Settings struct {
	Version  int               `json:"version"`
	Settings map[string]string `json:"settings"`
}

// Key is one setting: its default and the values it takes.
type Key struct {
	Name    string
	Default string
	Values  []string
	Meaning string
}

// Keys are the only settings: the global flags of the spec that a person
// may want on by default. --yes and --dry-run are never settings: a yes is
// given for one run, and a dry run is asked for one run.
var Keys = []Key{
	{Name: "output", Default: "auto", Values: []string{"auto", "text", "json"},
		Meaning: "the output format at a terminal, as -o; piped output stays JSON"},
	{Name: "pretty", Default: "false", Values: []string{"false", "true"},
		Meaning: "indent JSON at a terminal, as --pretty; piped output stays one line"},
}

// KeyOf is the setting called name.
func KeyOf(name string) (Key, bool) {
	for _, k := range Keys {
		if k.Name == name {
			return k, true
		}
	}
	return Key{}, false
}

// CheckSetting refuses a key that is not a setting and a value the key
// does not take.
func CheckSetting(name, value string) error {
	k, ok := KeyOf(name)
	if !ok {
		var names []string
		for _, k := range Keys {
			names = append(names, k.Name)
		}
		return fmt.Errorf("%q is not a setting; the settings are %s", name, strings.Join(names, ", "))
	}
	for _, v := range k.Values {
		if v == value {
			return nil
		}
	}
	return fmt.Errorf("%s takes %s (got %q)", name, strings.Join(k.Values, ", "), value)
}

// ParseSettings reads the settings file, refusing what ParseSnippet refuses
// and every key or value CheckSetting refuses.
func ParseSettings(b []byte) (*Settings, error) {
	var s Settings
	if err := decode(b, &s); err != nil {
		return nil, err
	}
	if s.Version != Version {
		return nil, invalidf("version %d is not read by this release (it reads version %d)", s.Version, Version)
	}
	if s.Settings == nil {
		s.Settings = map[string]string{}
	}
	for k, v := range s.Settings {
		if err := CheckSetting(k, v); err != nil {
			return nil, invalid{err.Error()}
		}
	}
	return &s, nil
}

func decode(b []byte, v any) error {
	if len(b) > MaxFile {
		return invalidf("the file is over %d KiB", MaxFile>>10)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return invalidf("the file is not valid: %v", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return invalidf("the file holds more than one JSON value")
	}
	return nil
}

// Marshal is the file of v, indented, with a final line break.
func Marshal(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	b = append(b, '\n')
	if len(b) > MaxFile {
		return nil, invalidf("the file would be over %d KiB", MaxFile>>10)
	}
	return b, nil
}

// ReadFile reads a saved file, at most MaxFile bytes. It refuses anything
// but a regular file, so a link or a device in the folder is not followed
// into. A file that does not exist is fs.ErrNotExist.
func ReadFile(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, invalidf("%s is not a regular file", path)
	}
	if st.Size() > MaxFile {
		return nil, invalidf("%s is over %d KiB", path, MaxFile>>10)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, invalidf("%s is over %d KiB", path, MaxFile>>10)
	}
	return b, nil
}

// WriteFile writes b to path whole or not at all: into a new file in a
// private folder beside it, then renamed over it. The folders it makes are
// mode 0700 and the file 0600 (less the umask). On Windows modes do not
// apply: the file takes the access rules of its folder, which is in the
// user's own profile.
func WriteFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return filex.Write(path, 0o600, func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	})
}

// IsNotExist says whether err is a missing file.
func IsNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// snippetPath is the file of the snippet name, after CheckName.
func snippetPath(name string) (string, error) {
	if err := CheckName(name); err != nil {
		return "", err
	}
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "snippets", name+".json"), nil
}

// SnippetPath is the file that holds, or would hold, the snippet name.
func SnippetPath(name string) (string, error) { return snippetPath(name) }

// LoadSnippet reads the snippet name. One that is not saved is ErrNotFound.
func LoadSnippet(name string) (*Snippet, error) {
	p, err := snippetPath(name)
	if err != nil {
		return nil, err
	}
	b, err := ReadFile(p)
	if IsNotExist(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s, err := ParseSnippet(b)
	if err != nil {
		return nil, invalidf("%s: %v", p, err)
	}
	s.Name = name
	return s, nil
}

// SaveSnippet writes s under its name, whole or not at all.
func SaveSnippet(s *Snippet) error {
	s.Version = Version
	if err := s.Check(); err != nil {
		return err
	}
	p, err := snippetPath(s.Name)
	if err != nil {
		return err
	}
	b, err := Marshal(s)
	if err != nil {
		return err
	}
	return WriteFile(p, b)
}

// SnippetExists says whether a file holds the snippet name.
func SnippetExists(name string) (bool, error) {
	p, err := snippetPath(name)
	if err != nil {
		return false, err
	}
	_, err = os.Lstat(p)
	if IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// ListSnippets reads every saved snippet, by name. A file that cannot be
// read is listed by name with its error, so one bad file hides no other.
func ListSnippets() ([]*Snippet, map[string]error, error) {
	dir, err := Dir()
	if err != nil {
		return nil, nil, err
	}
	ents, err := os.ReadDir(filepath.Join(dir, "snippets"))
	if IsNotExist(err) {
		return []*Snippet{}, map[string]error{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	list, bad := []*Snippet{}, map[string]error{}
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || CheckName(name) != nil {
			continue
		}
		s, err := LoadSnippet(name)
		if err != nil {
			bad[name] = err
			continue
		}
		list = append(list, s)
	}
	return list, bad, nil
}

// RenameSnippet moves the snippet from to the name to. It refuses a name
// that is taken (fs.ErrExist) and a snippet that is not saved.
func RenameSnippet(from, to string) error {
	src, err := snippetPath(from)
	if err != nil {
		return err
	}
	dst, err := snippetPath(to)
	if err != nil {
		return err
	}
	if _, err := LoadSnippet(from); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		return fs.ErrExist
	}
	return os.Rename(src, dst)
}

// RemoveSnippet removes the file of the snippet name.
func RemoveSnippet(name string) error {
	p, err := snippetPath(name)
	if err != nil {
		return err
	}
	st, err := os.Lstat(p)
	if IsNotExist(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return invalidf("%s is not a regular file", p)
	}
	return os.Remove(p)
}

// SettingsPath is the file of the settings.
func SettingsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// LoadSettings reads the settings; with no file, none is set.
func LoadSettings() (*Settings, error) {
	p, err := SettingsPath()
	if err != nil {
		return nil, err
	}
	b, err := ReadFile(p)
	if IsNotExist(err) {
		return &Settings{Version: Version, Settings: map[string]string{}}, nil
	}
	if err != nil {
		return nil, err
	}
	s, err := ParseSettings(b)
	if err != nil {
		return nil, invalidf("%s: %v", p, err)
	}
	return s, nil
}

// SaveSettings writes the settings, whole or not at all.
func SaveSettings(s *Settings) error {
	p, err := SettingsPath()
	if err != nil {
		return err
	}
	s.Version = Version
	b, err := Marshal(s)
	if err != nil {
		return err
	}
	return WriteFile(p, b)
}
