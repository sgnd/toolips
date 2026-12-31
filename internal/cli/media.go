package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/enginex"
	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

// The video and audio commands that run ffmpeg. ffmpeg reads and writes
// local files only: both paths carry the file: protocol and the input may
// open no other protocol, so a name or a playlist never reaches the network.

const ffmpegHelp = `This command runs ffmpeg: the one Toolips installed and checked with
` + "`toolips engine install ffmpeg`" + `, else the one on PATH; the answer names
which ran. Without either it is ENGINE_MISSING (exit 3) and nothing is
downloaded. ffmpeg reads only single media files (MP4, MOV, MKV, WebM, AVI,
GIF, MP3, AAC, WAV, FLAC, Ogg, ASF, MPEG-TS), never a list of other files
such as a playlist. A file ffmpeg cannot read or write is
COMMAND_FAILED (exit 1), with ffmpeg's last line. The output appears whole
or not at all.`

var (
	videoFormats = []string{".mp4", ".mkv", ".webm", ".mov", ".avi", ".gif"}
	audioFormats = []string{".mp3", ".m4a", ".aac", ".wav", ".flac", ".ogg", ".opus"}
)

// mediaFormats are the only container formats ffmpeg may read for these
// commands. Formats that list other files (playlists, concat lists, image
// sequences) are left out, so an input can only be read as itself.
const mediaFormats = "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,gif,mp3,aac,wav,flac,ogg,asf,mpegts"

// engineUsed names the copy of an engine that ran.
type engineUsed struct {
	Name string `json:"name"`
	Path string `json:"path"`
	From string `json:"from"` // "installed" or "path"
}

type mediaOut struct {
	filesOut
	Engine engineUsed `json:"engine"`
}

func (m mediaOut) Text() string {
	return m.filesOut.Text() + "ffmpeg: " + out.SafeText(m.Engine.Path) + " (" + m.Engine.From + ")\n"
}

// findFFmpeg is the ffmpeg to run, or ENGINE_MISSING.
func findFFmpeg() (engineUsed, error) { return findEngine("ffmpeg") }

// findEngine is the copy of the engine called name to run, or
// ENGINE_MISSING.
func findEngine(name string) (engineUsed, error) {
	e, err := enginex.Lookup(name)
	if err == nil {
		p, from, err := enginex.Find(e)
		if err != nil {
			return engineUsed{}, engineDirError(err)
		}
		if p != "" {
			return engineUsed{Name: e.Name, Path: p, From: from}, nil
		}
	}
	return engineUsed{}, out.E(out.CodeEngineMissing, engineInstallHint(name), "this command needs %s, and none is installed", name)
}

// ffmpegArgs is every ffmpeg argument list: the protocol and format lists
// come before the input, the input and output are file: paths, so a name
// that starts with "-" stays a file, and extra goes between them. An empty
// tmp means no output (only the input is read).
func ffmpegArgs(loglevel, src string, extra []string, tmp string) []string {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", loglevel, "-protocol_whitelist", "file", "-format_whitelist", mediaFormats, "-i", "file:" + src}
	args = append(args, extra...)
	if tmp != "" {
		args = append(args, "-y", "file:"+tmp)
	}
	return args
}

// mediaInput checks that in is a file and returns its absolute path.
func mediaInput(in string) (string, error) {
	if err := requirePDFFiles([]string{in}); err != nil { // any file; refuses a folder
		return "", err
	}
	src, err := filepath.Abs(in)
	if err != nil {
		return "", out.E(out.CodeReadFailed, "check the file path", "%s: %v", in, err)
	}
	return src, nil
}

// ffmpegFailed is the error of a failed ffmpeg run.
func ffmpegFailed(fe *ffmpegError) error {
	return out.E(out.CodeCommandFailed, "check that the input is a media file ffmpeg reads", "ffmpeg: %s", fe.last)
}

// ffmpegConvert writes in to the --to file through ffmpeg with extra
// arguments between input and output. The extension of --to must be one of
// formats; extra may depend on it.
func ffmpegConvert(cmd *cobra.Command, in string, formats []string, extra ...string) error {
	return ffmpegWrite(cmd, in, formats, func(string) []string { return extra })
}

func ffmpegWrite(cmd *cobra.Command, in string, formats []string, extra func(ext string) []string) error {
	src, err := mediaInput(in)
	if err != nil {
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
	eng, err := findFFmpeg()
	if err != nil {
		return err
	}
	res := mediaOut{filesOut: newFilesOut([]string{to}, ""), Engine: eng}
	if g.dryRun {
		return done(cmd, res)
	}
	err = filex.Stage(to, func(tmp string) error {
		_, err := runFFmpeg(eng.Path, ffmpegArgs("error", src, extra(ext), tmp))
		return err
	})
	var fe *ffmpegError
	switch {
	case handedOff(err):
		return err
	case errors.As(err, &fe):
		return ffmpegFailed(fe)
	case err != nil:
		return writeFailed(to, err)
	}
	return done(cmd, res)
}

type ffmpegError struct{ last string }

func (e *ffmpegError) Error() string { return "ffmpeg: " + e.last }

// runFFmpeg runs bin with args, without a shell or terminal input, and
// returns the first 64 KiB it wrote to stderr. A signal to Toolips reaches
// it too. In a command it starts the long run instead (errDetached); in
// the long run it waits for its turn and copies stderr to the run's log.
func runFFmpeg(bin string, args []string) (string, error) {
	return runFFmpegKeep(bin, args, 64<<10)
}

// runFFmpegKeep is runFFmpeg keeping the first keep bytes of stderr.
func runFFmpegKeep(bin string, args []string, keep int) (string, error) {
	if runChild == nil && longRuns {
		return "", startRun()
	}
	c := exec.CommandContext(context.Background(), bin, args...)
	var stderr bytes.Buffer
	var w io.Writer = &limitWriter{w: &stderr, n: keep}
	if runChild != nil {
		if err := runChild.Heavy(); err != nil {
			return "", &ffmpegError{last: "waiting for the run before: " + err.Error()}
		}
		w = io.MultiWriter(w, runChild.Log())
	}
	c.Stderr = w
	if err := c.Start(); err != nil {
		return "", &ffmpegError{last: err.Error()}
	}
	child.Store(c)
	err := c.Wait()
	child.Store(nil)
	if err != nil && runChild != nil && runChild.StopAsked() {
		// The stop's signal ended the engine before it reached Toolips' own
		// handler: the answer is the same as the handler's.
		return stderr.String(), cancelledError(syscall.SIGTERM, nil)
	}
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		last := strings.TrimSpace(lines[len(lines)-1])
		if last == "" {
			last = err.Error()
		}
		return stderr.String(), &ffmpegError{last: last}
	}
	return stderr.String(), nil
}

func videoConvert() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Write a video in the format of the --to extension:
` + strings.Join(videoFormats, ", ") + `.
ffmpeg picks the usual codecs of that format.

` + ffmpegHelp,
		Example: `  toolips video convert clip.mov --to clip.mp4
  toolips video convert clip.mp4 --to clip.gif`,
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
		Example: `  toolips audio convert talk.wav --to talk.mp3
  toolips audio convert lecture.mp4 --to lecture.m4a`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return ffmpegConvert(cmd, args[0], audioFormats, "-vn") },
	}
	addWriteFlags(cmd)
	return cmd
}
