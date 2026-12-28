package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sgnd/toolips/internal/confx"
	"github.com/sgnd/toolips/internal/out"
)

func configHelp() string {
	var b strings.Builder
	b.WriteString(`The settings are kept in "toolips/config.json" inside your config folder
(~/.config on Linux, ~/Library/Application Support on macOS, %AppData% on
Windows), mode 0600 in a folder of mode 0700; on Windows the file takes the
access rules of its folder. A flag on the command line always wins over a
setting, and a setting applies at a terminal only: piped output never
changes. A settings file that cannot be read is ignored by every other
command, which says so once on stderr. These are the only settings; any
other key is refused:

`)
	for _, k := range confx.Keys {
		fmt.Fprintf(&b, "  %s: %s (default %s)\n      %s\n", k.Name, strings.Join(k.Values, ", "), k.Default, k.Meaning)
	}
	b.WriteString("\n--yes and --dry-run are never settings.")
	return b.String()
}

type settingOut struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Default string `json:"default"`
	Set     bool   `json:"set"`
}

func (s settingOut) Text() string {
	src := "default"
	if s.Set {
		src = "set"
	}
	return fmt.Sprintf("%s = %s (%s)\n", s.Key, s.Value, src)
}

type settingsOut struct {
	File     string       `json:"file"`
	Settings []settingOut `json:"settings"`
	Note     string       `json:"note,omitempty"`
}

func (s settingsOut) Text() string {
	var b strings.Builder
	for _, x := range s.Settings {
		b.WriteString(x.Text())
	}
	b.WriteString("file: " + s.File + "\n")
	if s.Note != "" {
		b.WriteString(s.Note + "\n")
	}
	return b.String()
}

func settingOf(s *confx.Settings, k confx.Key) settingOut {
	v, ok := s.Settings[k.Name]
	if !ok {
		v = k.Default
	}
	return settingOut{Key: k.Name, Value: v, Default: k.Default, Set: ok}
}

func loadSettings() (*confx.Settings, error) {
	s, err := confx.LoadSettings()
	if errors.Is(err, confx.ErrInvalid) {
		return nil, out.E(out.CodeJSONInvalid, "fix or remove that file; the settings then take their defaults", "%v", err)
	}
	if err != nil {
		return nil, out.E(out.CodeReadFailed, "check that your config folder can be read", "cannot read the settings: %v", err)
	}
	return s, nil
}

func configKey(name string) (confx.Key, error) {
	k, ok := confx.KeyOf(name)
	if !ok {
		return k, out.Usage("%v", confx.CheckSetting(name, ""))
	}
	return k, nil
}

func configGet() *cobra.Command {
	return &cobra.Command{
		Long:    "Print one setting, and whether it was set or takes its default.\n\n" + configHelp(),
		Example: `  toolips config get output`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := configKey(args[0])
			if err != nil {
				return err
			}
			s, err := loadSettings()
			if err != nil {
				return err
			}
			return done(cmd, settingOf(s, k))
		},
	}
}

func configSet() *cobra.Command {
	return &cobra.Command{
		Long:    "Set one setting. Setting a key to its default removes it from the file.\n\n" + configHelp(),
		Example: `  toolips config set pretty true`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := configKey(args[0])
			if err != nil {
				return err
			}
			if err := confx.CheckSetting(k.Name, args[1]); err != nil {
				return out.Usage("%v", err)
			}
			s, err := loadSettings()
			if err != nil {
				return err
			}
			if args[1] == k.Default {
				delete(s.Settings, k.Name)
			} else {
				s.Settings[k.Name] = args[1]
			}
			res := settingOf(s, k)
			if g.dryRun {
				return done(cmd, res)
			}
			if err := confx.SaveSettings(s); err != nil {
				return out.E(out.CodeWriteFailed, "check that your config folder can be written", "cannot save the settings: %v", err)
			}
			return done(cmd, res)
		},
	}
}

func configShow() *cobra.Command {
	return &cobra.Command{
		Long:    "Show every setting with its value and the file they are kept in.\n\n" + configHelp(),
		Example: `  toolips config show`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := loadSettings()
			if err != nil {
				return err
			}
			p, _ := confx.SettingsPath()
			res := settingsOut{File: p}
			for _, k := range confx.Keys {
				res.Settings = append(res.Settings, settingOf(s, k))
			}
			if _, err := os.Stat(p); err != nil {
				res.Note = "no settings file: every setting takes its default"
			}
			return done(cmd, res)
		},
	}
}

// stdoutIsTerminal says whether standard output is a terminal. Tests
// replace it.
var stdoutIsTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }

// applySettings sets the global flags that the command line left alone
// from the settings, at a terminal only: piped output never changes. A
// settings file that cannot be read is ignored here, with one line on
// stderr; only the config commands fail on it.
func applySettings(cmd *cobra.Command) {
	if strings.HasPrefix(commandID(cmd), "config.") {
		return
	}
	s, err := loadSettings()
	if err != nil {
		var oe *out.Error
		msg := err.Error()
		if errors.As(err, &oe) {
			msg = oe.Message
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "toolips: the settings file was ignored (%s); `toolips config show` says why\n", out.SafeText(msg))
		return
	}
	if !stdoutIsTerminal() {
		return
	}
	if v, ok := s.Settings["output"]; ok && !cmd.Flags().Changed("output") {
		g.output = v
	}
	if v, ok := s.Settings["pretty"]; ok && !cmd.Flags().Changed("pretty") {
		g.pretty = v == "true"
	}
}
