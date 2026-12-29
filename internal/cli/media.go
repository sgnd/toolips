package cli

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/enginex"
	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

// The video and audio commands that run ffmpeg. ffmpeg reads and writes
// local files only: both paths carry the file: protocol and the input may
// open no other protocol, so a name or a playlist never reaches the network.

const ffmpegHelp = `This command runs ffmpeg: the one on PATH, else the one Toolips installed
with ` + "`toolips engine install ffmpeg`" + `. Without either it is ENGINE_MISSING
(exit 3) and nothing is downloaded. A file ffmpeg cannot read or write is
COMMAND_FAILED (exit 1), with ffmpeg's last line. The output appears whole
or not at all.`

var (
	videoFormats = []string{".mp4", ".mkv", ".webm", ".mov", ".avi", ".gif"}
	audioFormats = []string{".mp3", ".m4a", ".aac", ".wav", ".flac", ".ogg", ".opus"}
)

// findFFmpeg is the ffmpeg to run, or ENGINE_MISSING.
func findFFmpeg() (string, error) {
	e, err := enginex.Lookup("ffmpeg")
	if err == nil {
		if p, _ := enginex.Find(e); p != "" {
			return p, nil
		}
	}
	return "", out.E(out.CodeEngineMissing, engineInstallHint("ffmpeg"), "this command needs ffmpeg, and none is installed")
}

// ffmpegConvert writes in to the --to file through ffmpeg with extra
// arguments between input and output. The extension of --to must be one of
// formats.
func ffmpegConvert(cmd *cobra.Command, in string, formats []string, extra ...string) error {
	if err := requirePDFFiles([]string{in}); err != nil { // any file; refuses a folder
		return err
	}
	to, _ := outTarget(cmd)
	ext := strings.ToLower(filepath.Ext(to))
	if to == "" || !slices.Contains(formats, ext) {
		return out.Usage("--to must name a file ending in %s", strings.Join(formats, ", "))
	}
	if err := refuseOverwrite(cmd, to); err != nil {
		return err
	}
	bin, err := findFFmpeg()
	if err != nil {
		return err
	}
	if g.dryRun {
		return done(cmd, newFilesOut([]string{to}, ""))
	}
	src, err := filepath.Abs(in)
	if err != nil {
		return out.E(out.CodeReadFailed, "check the file path", "%s: %v", in, err)
	}
	err = filex.Stage(to, func(tmp string) error {
		args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-protocol_whitelist", "file", "-i", "file:" + src}
		args = append(append(args, extra...), "-y", "file:"+tmp)
		return runFFmpeg(bin, args)
	})
	var fe *ffmpegError
	switch {
	case errors.As(err, &fe):
		return out.E(out.CodeCommandFailed, "check that the input is a media file ffmpeg reads", "ffmpeg: %s", fe.last)
	case err != nil:
		return writeFailed(to, err)
	}
	return done(cmd, newFilesOut([]string{to}, ""))
}

type ffmpegError struct{ last string }

func (e *ffmpegError) Error() string { return "ffmpeg: " + e.last }

// runFFmpeg runs bin with args, without a shell or terminal input. A signal
// to Toolips reaches it too.
func runFFmpeg(bin string, args []string) error {
	c := exec.CommandContext(context.Background(), bin, args...)
	var stderr bytes.Buffer
	c.Stderr = &limitWriter{w: &stderr, n: 64 << 10}
	if err := c.Start(); err != nil {
		return &ffmpegError{last: err.Error()}
	}
	child.Store(c)
	err := c.Wait()
	child.Store(nil)
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		last := strings.TrimSpace(lines[len(lines)-1])
		if last == "" {
			last = err.Error()
		}
		return &ffmpegError{last: last}
	}
	return nil
}

func videoConvert() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Write a video in the format of the --to extension:
` + strings.Join(videoFormats, ", ") + `.
ffmpeg picks the usual codecs of that format.

` + ffmpegHelp,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return ffmpegConvert(cmd, args[0], videoFormats) },
	}
	addWriteFlags(cmd)
	return cmd
}

func audioConvert() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Write the sound of an audio or video file in the format of the --to
extension: ` + strings.Join(audioFormats, ", ") + `.
A video's picture is left out.

` + ffmpegHelp,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return ffmpegConvert(cmd, args[0], audioFormats, "-vn") },
	}
	addWriteFlags(cmd)
	return cmd
}
