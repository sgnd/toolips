package cli

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/subx"
)

// The subtitle commands: convert and edit. Subtitles are text files; no
// video is read and no engine is needed.

const subtitleInputHelp = `The input is FILE, or the whole of stdin when FILE is left out or is "-".
It may be at most 16 MiB of UTF-8 text with up to 100000 cues. Its format
is its extension (.srt or .vtt), or for stdin and other names WebVTT when
it starts with WEBVTT, else SubRip. A file that is not valid in its format
is SUBTITLE_INVALID (exit 2), with the line.`

// readSubtitles reads the input and its format.
func readSubtitles(cmd *cobra.Command, args []string) ([]subx.Cue, string, error) {
	b, err := readDataBytes(cmd, args)
	if err != nil {
		return nil, "", err
	}
	format := subx.Detect(b)
	if len(args) == 1 {
		if f := subtitleExt(args[0]); f != "" {
			format = f
		}
	}
	cues, err := subx.Parse(b, format)
	var se *subx.SyntaxError
	switch {
	case errors.As(err, &se):
		return nil, "", out.E(out.CodeSubtitleInvalid, "fix the input at the line the message names", "the input is not valid %s: %v", subtitleName(format), se)
	case errors.Is(err, subx.ErrTooMany):
		return nil, "", out.E(out.CodeInputTooLarge, "split the file into smaller ones", "%v", err)
	case err != nil:
		return nil, "", out.E(out.CodeCommandFailed, "report it as a bug in Toolips", "%v", err)
	}
	return cues, format, nil
}

func subtitleExt(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".srt":
		return "srt"
	case ".vtt":
		return "vtt"
	}
	return ""
}

func subtitleName(format string) string {
	if format == "vtt" {
		return "WebVTT"
	}
	return "SubRip"
}

type subtitleOut struct {
	From         string   `json:"from"`
	Format       string   `json:"format"`
	CueCount     int      `json:"cue_count"`
	DroppedCount int      `json:"dropped_count"`
	Bytes        int      `json:"bytes"`
	Result       string   `json:"text,omitempty"`
	Files        []string `json:"files,omitempty"`
	Note         string   `json:"note,omitempty"`
}

func (d subtitleOut) Text() string {
	if len(d.Files) > 0 || d.Note != "" {
		return newFilesOut(d.Files, d.Note).Text()
	}
	return out.SafeText(d.Result)
}

func subtitleResult(cmd *cobra.Command, from, format string, cues []subx.Cue, dropped int) error {
	b := subx.Write(cues, format)
	return writeOrPrint(cmd, b, func(files []string, note string) any {
		d := subtitleOut{From: from, Format: format, CueCount: len(cues), DroppedCount: dropped, Bytes: len(b), Files: files, Note: note}
		if files == nil && note == "" {
			d.Result = string(b)
		}
		return d
	})
}

func videoSubtitleConvert() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Long: `Convert a subtitle file between SubRip (.srt) and WebVTT (.vtt).

The times and the text of each cue stay. To SubRip the cues are numbered
from 1, and WebVTT's cue settings (position, alignment), its NOTE, STYLE
and REGION blocks and its cue names are left out; to WebVTT the SubRip
numbers become no names. A blank line inside a cue's text would end the
cue, so it is dropped.

` + subtitleInputHelp + `

The target format is the extension of --to (.srt or .vtt), or --format when
the result is printed.`,
		Example: `  toolips video subtitle convert movie.srt --to movie.vtt
  toolips video subtitle convert talk.vtt --format srt`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			to, _ := outTarget(cmd)
			target, err := subtitleTarget(to, format)
			if err != nil {
				return err
			}
			cues, from, err := readSubtitles(cmd, args)
			if err != nil {
				return err
			}
			if from == target {
				return out.Usage("the input is %s already: choose the other format", subtitleName(from))
			}
			return subtitleResult(cmd, from, target, cues, 0)
		},
	}
	cmd.Flags().StringVar(&format, "format", "", flagDict["format"].usage+": srt or vtt")
	addWriteFlags(cmd)
	return cmd
}

// subtitleTarget is the format to write: the extension of --to, or
// --format; both given must agree.
func subtitleTarget(to, format string) (string, error) {
	if format != "" && !slices.Contains(subx.Formats, format) {
		return "", out.Usage("--format must be srt or vtt (got %q)", format)
	}
	ext := ""
	if to != "" {
		if ext = subtitleExt(to); ext == "" && format == "" {
			return "", out.Usage("%s has no extension that names srt or vtt; add one, or use --format", to)
		}
	}
	switch {
	case ext != "" && format != "" && ext != format:
		return "", out.Usage("--to %s says %s but --format says %s; use one of them", to, ext, format)
	case format != "":
		return format, nil
	case ext != "":
		return ext, nil
	}
	return "", out.Usage("name the format to write: --format srt|vtt, or a --to file with that extension").
		WithHint("for example `toolips video subtitle convert movie.srt --to movie.vtt`")
}

// parseStretch reads --stretch: a number, or a fraction such as 25/23.976.
func parseStretch(s string) (float64, error) {
	num, den, isFrac := strings.Cut(s, "/")
	a, err := strconv.ParseFloat(strings.TrimSpace(num), 64)
	b := 1.0
	if err == nil && isFrac {
		b, err = strconv.ParseFloat(strings.TrimSpace(den), 64)
	}
	if err != nil || b == 0 || a/b < 0.1 || a/b > 10 {
		return 0, out.Usage("--stretch must be a number from 0.1 to 10, or a fraction such as 25/23.976 (got %q)", s)
	}
	return a / b, nil
}

func videoSubtitleEdit() *cobra.Command {
	var shift time.Duration
	var stretch string
	cmd := &cobra.Command{
		Long: `Move the times of a subtitle file so it fits its video. Give one or both:

  --shift D      move every cue by D: 1.5s later, -500ms earlier, 1m2s
  --stretch F    multiply every time by F, for subtitles made for another
                 frame rate: 25/23.976 makes them slower, 23.976/25 faster

A stretch applies before the shift. A cue that would end at or before 0 is
dropped (data.dropped_count counts them); one that would start before 0
starts at 0. Times are rounded to the millisecond. The text, the order of
the cues and the format stay; write another format with
` + "`toolips video subtitle convert`" + `.

` + subtitleInputHelp + `

The result is printed, or written to --to, which must have the input's
extension.`,
		Example: `  toolips video subtitle edit movie.srt --shift 2.5s --to movie-fixed.srt
  toolips video subtitle edit movie.srt --stretch 25/23.976 --to movie-fixed.srt
  toolips video subtitle edit talk.vtt --shift -800ms`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("shift") && !cmd.Flags().Changed("stretch") {
				return out.Usage("give --shift, --stretch or both")
			}
			factor := 1.0
			if cmd.Flags().Changed("stretch") {
				f, err := parseStretch(stretch)
				if err != nil {
					return err
				}
				factor = f
			}
			cues, format, err := readSubtitles(cmd, args)
			if err != nil {
				return err
			}
			if to, _ := outTarget(cmd); to != "" && subtitleExt(to) != format {
				return out.Usage("--to %s must end in .%s, the format of the input", to, format).
					WithHint("to change the format, run `toolips video subtitle convert`")
			}
			kept, dropped, err := subx.Edit(cues, shift, factor)
			if err != nil {
				return out.Usage("%v: choose a smaller --shift or --stretch", err)
			}
			return subtitleResult(cmd, format, format, kept, dropped)
		},
	}
	cmd.Flags().DurationVar(&shift, "shift", 0, "move every cue by this time, such as 1.5s or -500ms")
	cmd.Flags().StringVar(&stretch, "stretch", "", "multiply every time by this number or fraction, such as 25/23.976")
	addWriteFlags(cmd)
	return cmd
}
