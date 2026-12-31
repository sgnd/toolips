package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/enginex"
	"github.com/sgnd/toolips/internal/out"
)

// The engine commands: install, list, test and uninstall. An engine downloads
// only here, never inside the command that needs it.

func engineInstallHint(name string) string {
	return "run `toolips engine install " + name + "`, or put " + name + " on PATH"
}

func lookupEngine(name string) (enginex.Engine, error) {
	e, err := enginex.Lookup(name)
	if err != nil {
		return e, out.Usage("no engine %q; Toolips installs: %s", name, strings.Join(enginex.Names(), ", "))
	}
	return e, nil
}

func mib(n int64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }

type engineOut struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Licence  string `json:"licence"`
	Source   string `json:"source"`
	URL      string `json:"url"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Path     string `json:"path"`
	Verified bool   `json:"verified"`
	dry      bool
}

func (o engineOut) Text() string {
	head := "installed " + o.Name + " " + o.Version + " at " + out.SafeText(o.Path) + "\n"
	if o.dry {
		head = "would install " + o.Name + " " + o.Version + " at " + out.SafeText(o.Path) + "\n"
	}
	return head + "  source:  " + o.URL + "\n  size:    " + mib(o.Size) + "\n  sha256:  " + o.SHA256 + "\n  licence: " + o.Licence + "\n"
}

func engineInstall() *cobra.Command {
	return &cobra.Command{
		Long: `Download one engine into the folder of Toolips' own files ("engines" in
the user's config folder) and check it before it can run. Before the
download Toolips shows the engine's version, source, size, SHA-256 and
licence, and asks once; an agent needs --yes, which it adds only after the
user agreed. The size and SHA-256 are pinned in Toolips: a download that
differs in either is HASH_MISMATCH (exit 1) and nothing is kept. Only
https is used, and redirects only to the hosts pinned for the build.
Installing again replaces the installed copy. A system with no pinned
build is COMMAND_FAILED (exit 1): put the engine on PATH yourself.`,
		Example: `  toolips engine install ffmpeg`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := lookupEngine(args[0])
			if err != nil {
				return err
			}
			b, ok := e.BuildFor()
			if !ok {
				return out.E(out.CodeCommandFailed, "install "+e.Name+" with your system's package manager and put it on PATH",
					"Toolips has no build of %s for %s/%s", e.Name, runtime.GOOS, runtime.GOARCH)
			}
			root, err := enginex.Root()
			if err != nil {
				return out.E(out.CodeWriteFailed, "set HOME or XDG_CONFIG_HOME", "no folder for engines: %v", err)
			}
			res := engineOut{Name: e.Name, Version: e.Version, Licence: e.Licence, Source: e.Source, URL: b.URL,
				Size: b.Size, SHA256: b.SHA256, Path: filepath.Join(root, e.Name)}
			question := fmt.Sprintf("Install %s %s (%s) from %s: %s, SHA-256 %s, into %s.",
				e.Name, e.Version, e.Licence, b.URL, mib(b.Size), b.SHA256, res.Path)
			if err := confirm(cmd, question,
				out.E(out.CodeConfirmRequired, "tell the user the size ("+mib(b.Size)+") and source, ask them; once they agree, run it again with "+rerun("--yes"),
					"installing %s downloads %s and needs a person's yes", e.Name, mib(b.Size)),
				out.E(out.CodeConfirmRequired, "run it again and answer y", "nothing was downloaded: you answered no")); err != nil {
				return err
			}
			if g.dryRun {
				res.dry = true
				return done(cmd, res)
			}
			path, err := enginex.Install(context.Background(), e, b)
			if err != nil {
				return installError(e, err)
			}
			res.Path, res.Verified = path, true
			return done(cmd, res)
		},
	}
}

// engineDirError is the error of an engines folder that is not safe.
func engineDirError(err error) error {
	return out.E(out.CodeWriteFailed, "make the folder yours and writable by you only (chmod 700), or remove it", "%v", err)
}

// installError is the error code of a failed install.
func installError(e enginex.Engine, err error) error {
	if errors.Is(err, enginex.ErrUnsafeDir) {
		return engineDirError(err)
	}
	var he *enginex.HTTPError
	var ue *url.Error
	switch {
	case errors.Is(err, enginex.ErrChecksum), errors.Is(err, enginex.ErrSize):
		return out.E(out.CodeHashMismatch, "nothing was kept; try again later, and report it if it repeats", "%s: %v", e.Name, err)
	case errors.Is(err, enginex.ErrArchive):
		return out.E(out.CodeCommandFailed, "nothing was kept; report it as a bug in Toolips", "%s: %v", e.Name, err)
	case errors.As(err, &he), errors.Is(err, enginex.ErrRedirect):
		return out.E(out.CodeHTTPDenied, "nothing was kept; try again later", "downloading %s: %v", e.Name, err)
	case errors.Is(err, enginex.ErrNetwork):
		return out.E(out.CodeHostUnreachable, "nothing was kept; check the network connection and run it again", "downloading %s: %v", e.Name, err)
	case isTimeout(err):
		return out.E(out.CodeHostTimeout, "nothing was kept; try again on a faster connection", "downloading %s: %v", e.Name, err)
	case errors.As(err, &ue):
		return out.E(out.CodeHostUnreachable, "check the network connection and proxy settings", "downloading %s: %v", e.Name, err)
	}
	return out.E(out.CodeWriteFailed, "check that the folder of Toolips' own files can be written", "installing %s: %v", e.Name, err)
}

type engineListItem struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Licence   string `json:"licence"`
	Size      int64  `json:"size"`
	Available bool   `json:"available"` // Toolips has a build for this system
	Installed string `json:"installed"` // the copy Toolips installed, or ""
	Uses      string `json:"uses"`      // the copy a command runs, or ""
	From      string `json:"from"`      // "installed", "path" or ""
}

type engineListOut struct {
	Engines []engineListItem `json:"engines"`
}

func (l engineListOut) Text() string {
	var b strings.Builder
	for _, e := range l.Engines {
		state := "not installed"
		switch e.From {
		case enginex.FromInstalled:
			state = "installed: " + out.SafeText(e.Uses)
		case enginex.FromPath:
			state = "on PATH: " + out.SafeText(e.Uses)
		}
		size := "no build for this system"
		if e.Available {
			size = mib(e.Size)
		}
		fmt.Fprintf(&b, "%s %s (%s, %s): %s\n", e.Name, e.Version, e.Licence, size, state)
	}
	return b.String()
}

func engineList() *cobra.Command {
	return &cobra.Command{
		Long: `List the engines Toolips can install: version, licence, download size,
and which copy a command runs: the one Toolips installed and checked
first, else the one on PATH.`,
		Example: `  toolips engine list`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			res := engineListOut{Engines: []engineListItem{}}
			for _, e := range enginex.Catalogue {
				b, ok := e.BuildFor()
				it := engineListItem{Name: e.Name, Version: e.Version, Licence: e.Licence, Size: b.Size, Available: ok}
				var err error
				if it.Uses, it.From, err = enginex.Find(e); err != nil {
					return engineDirError(err)
				}
				if it.From == enginex.FromInstalled {
					it.Installed = it.Uses
				}
				res.Engines = append(res.Engines, it)
			}
			return done(cmd, res)
		},
	}
}

type engineRemoveOut struct {
	Name    string `json:"name"`
	Removed bool   `json:"removed"`
	Path    string `json:"path"`
	dry     bool
}

func (o engineRemoveOut) Text() string {
	switch {
	case o.Path == "":
		return o.Name + " is not installed by Toolips; nothing to remove\n"
	case o.dry:
		return "would remove " + out.SafeText(o.Path) + "\n"
	}
	return "removed " + out.SafeText(o.Path) + "\n"
}

func engineUninstall() *cobra.Command {
	return &cobra.Command{
		Long: `Remove the copy of an engine that Toolips installed. A copy on PATH is
the machine's own and is never touched.`,
		Example: `  toolips engine uninstall ffmpeg`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := lookupEngine(args[0])
			if err != nil {
				return err
			}
			res := engineRemoveOut{Name: e.Name, dry: g.dryRun}
			if res.Path, err = enginex.Installed(e); err != nil {
				return engineDirError(err)
			}
			if res.Path == "" || g.dryRun {
				return done(cmd, res)
			}
			if res.Removed, err = enginex.Remove(e); err != nil {
				return out.E(out.CodeWriteFailed, "remove the folder by hand", "removing %s: %v", e.Name, err)
			}
			return done(cmd, res)
		},
	}
}

type engineTestOut struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	From    string `json:"from"`
	Version string `json:"version"` // the first line the program prints
	Pinned  string `json:"pinned"`  // the version Toolips installs
}

func (o engineTestOut) Text() string {
	return o.Name + " runs: " + out.SafeText(o.Version) + "\n  path: " + out.SafeText(o.Path) + " (" + o.From + ")\n"
}

// engineVersionTimeout bounds `engine test`: printing a version is quick.
const engineVersionTimeout = 20 * time.Second

func engineTest() *cobra.Command {
	return &cobra.Command{
		Long: `Run the copy of an engine that commands use (the one Toolips installed
and checked first, else the one on PATH) and print its version. It runs
the program with its version flag only: it reads no file and downloads nothing.
Without either copy it is ENGINE_MISSING (exit 3); a copy that does not
run is COMMAND_FAILED (exit 1).`,
		Example: `  toolips engine test ffmpeg`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := lookupEngine(args[0])
			if err != nil {
				return err
			}
			p, from, err := enginex.Find(e)
			if err != nil {
				return engineDirError(err)
			}
			if p == "" {
				return out.E(out.CodeEngineMissing, engineInstallHint(e.Name), "%s is not installed", e.Name)
			}
			ctx, cancel := context.WithTimeout(context.Background(), engineVersionTimeout)
			defer cancel()
			vargs := e.VersionArgs
			if e.Name == "libreoffice" { // its own profile, so the user's is never touched
				profile, drop, err := newOfficeProfile()
				if err != nil {
					return out.E(out.CodeWriteFailed, "check the temporary folder", "%v", err)
				}
				defer drop()
				vargs = []string{profile, "--headless", "--version"}
			}
			c := exec.CommandContext(ctx, p, vargs...)
			var stdout bytes.Buffer
			c.Stdout = &limitWriter{w: &stdout, n: 16 << 10}
			if err := c.Run(); err != nil {
				return out.E(out.CodeCommandFailed, "install it again with `toolips engine install "+e.Name+"`, or fix the copy on PATH", "%s does not run: %v", p, err)
			}
			first, _, _ := strings.Cut(strings.TrimSpace(stdout.String()), "\n")
			return done(cmd, engineTestOut{Name: e.Name, Path: p, From: from, Version: strings.TrimSpace(first), Pinned: e.Version})
		},
	}
}
