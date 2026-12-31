package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
)

// The video and audio commands beyond convert: compress, trim, extract and
// show. Each runs ffmpeg through ffmpegArgs, so they read and write local
// single media files only, as convert does.

var (
	compressVideoFormats = []string{".mp4", ".mkv", ".mov"}
	compressAudioFormats = []string{".mp3", ".m4a", ".aac", ".ogg", ".opus"}
	frameFormats         = []string{".png", ".jpg"}
	clockPart            = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
)

const timeHelp = `--start and --end are times in the file: seconds (90, 1.5) or
[HH:]MM:SS[.ms] (1:30, 01:02:03.5).`

// parseClock reads a time in the file as seconds.
func parseClock(flag, s string) (float64, error) {
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, out.Usage("--%s is %q; give seconds or [HH:]MM:SS", flag, s)
	}
	var secs float64
	for i, p := range parts {
		last := i == len(parts)-1
		if !clockPart.MatchString(p) || (!last && strings.Contains(p, ".")) {
			return 0, out.Usage("--%s is %q; give seconds or [HH:]MM:SS", flag, s)
		}
		v, _ := strconv.ParseFloat(p, 64)
		if i > 0 && v >= 60 {
			return 0, out.Usage("--%s is %q; minutes and seconds are below 60", flag, s)
		}
		secs = secs*60 + v
	}
	return secs, nil
}

// timeRange is the ffmpeg output options of --start and --end. need says
// that at least one must be given.
func timeRange(cmd *cobra.Command, need bool) ([]string, error) {
	start, _ := cmd.Flags().GetString("start")
	end, _ := cmd.Flags().GetString("end")
	if need && start == "" && end == "" {
		return nil, out.Usage("give --start, --end or both")
	}
	var args []string
	var s float64
	if start != "" {
		v, err := parseClock("start", start)
		if err != nil {
			return nil, err
		}
		s = v
		args = append(args, "-ss", strconv.FormatFloat(v, 'f', 3, 64))
	}
	if end != "" {
		e, err := parseClock("end", end)
		if err != nil {
			return nil, err
		}
		if e <= s {
			return nil, out.Usage("--end (%s) must come after --start (%s)", end, start)
		}
		args = append(args, "-to", strconv.FormatFloat(e, 'f', 3, 64))
	}
	return args, nil
}

func addTimeFlags(cmd *cobra.Command, start, end string) {
	cmd.Flags().String("start", "", start)
	if end != "" {
		cmd.Flags().String("end", "", end)
	}
}

func videoCompress() *cobra.Command {
	var crf int
	cmd := &cobra.Command{
		Long: `Write a smaller video as H.264 with AAC sound, in the format of the --to
extension: ` + strings.Join(compressVideoFormats, ", ") + `. --crf is the H.264
quality setting, 18 to 35: higher makes a smaller file and a softer
picture; 26 is a good start. The size of the picture stays.

` + ffmpegHelp,
		Example: `  toolips video compress clip.mov --to small.mp4
  toolips video compress clip.mov --crf 30 --to small.mp4`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if crf < 18 || crf > 35 {
				return out.Usage("--crf is %d; give 18 to 35", crf)
			}
			n := strconv.Itoa(crf)
			return ffmpegWrite(cmd, args[0], compressVideoFormats, func(ext string) []string {
				x := []string{"-c:v", "libx264", "-preset", "medium", "-crf", n, "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k"}
				if ext != ".mkv" {
					x = append(x, "-movflags", "+faststart")
				}
				return x
			})
		},
	}
	addWriteFlags(cmd)
	cmd.Flags().IntVar(&crf, "crf", 26, "H.264 quality, 18 (sharp, large) to 35 (soft, small)")
	return cmd
}

func audioCompress() *cobra.Command {
	var kbps int
	cmd := &cobra.Command{
		Long: `Write the sound of an audio or video file at --bitrate kbit/s, in the
format of the --to extension: ` + strings.Join(compressAudioFormats, ", ") + `.
A video's picture is left out.

` + ffmpegHelp,
		Example: `  toolips audio compress talk.wav --to talk.mp3
  toolips audio compress talk.wav --bitrate 64 --to talk.mp3`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if kbps < 32 || kbps > 320 {
				return out.Usage("--bitrate is %d; give 32 to 320 kbit/s", kbps)
			}
			return ffmpegConvert(cmd, args[0], compressAudioFormats, "-vn", "-b:a", strconv.Itoa(kbps)+"k")
		},
	}
	addWriteFlags(cmd)
	cmd.Flags().IntVar(&kbps, "bitrate", 96, "kbit/s of the sound, 32 to 320")
	return cmd
}

// mediaTrim is video trim or audio trim.
func mediaTrim(long, example string, formats []string, extra ...string) *cobra.Command {
	cmd := &cobra.Command{
		Long:    long + "\n\n" + timeHelp + "\n\n" + ffmpegHelp,
		Example: example,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := timeRange(cmd, true)
			if err != nil {
				return err
			}
			return ffmpegConvert(cmd, args[0], formats, append(r, extra...)...)
		},
	}
	addWriteFlags(cmd)
	addTimeFlags(cmd, "where the part starts (default: the beginning)", "where the part ends (default: the end)")
	return cmd
}

func videoTrim() *cobra.Command {
	return mediaTrim(`Write the part of a video from --start to --end, in the format of the
--to extension: `+strings.Join(videoFormats, ", ")+`.`, `  toolips video trim clip.mp4 --start 0:10 --end 1:30 --to part.mp4
  toolips video trim clip.mp4 --start 90 --to rest.mp4`, videoFormats)
}

func audioTrim() *cobra.Command {
	return mediaTrim(`Write the part of an audio file from --start to --end, in the format
of the --to extension: `+strings.Join(audioFormats, ", ")+`.`, `  toolips audio trim talk.mp3 --start 0:10 --end 1:30 --to part.mp3
  toolips audio trim talk.mp3 --end 60 --to intro.mp3`, audioFormats, "-vn")
}

func videoExtract() *cobra.Command {
	formats := append(slices.Clone(audioFormats), frameFormats...)
	cmd := &cobra.Command{
		Long: `Take a part out of a video. --to with an audio extension
(` + strings.Join(audioFormats, ", ") + `) writes its sound, from --start
to --end when given. --to with .png or .jpg writes one picture, the frame
at --start (default: the first).

` + timeHelp + `

` + ffmpegHelp,
		Example: `  toolips video extract clip.mp4 --to sound.mp3
  toolips video extract clip.mp4 --start 1:30 --to frame.png`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			to, _ := outTarget(cmd)
			frame := slices.Contains(frameFormats, strings.ToLower(filepath.Ext(to)))
			if end, _ := cmd.Flags().GetString("end"); frame && end != "" {
				return out.Usage("a picture is one frame: give --start only")
			}
			r, err := timeRange(cmd, false)
			if err != nil {
				return err
			}
			return ffmpegWrite(cmd, args[0], formats, func(ext string) []string {
				if slices.Contains(frameFormats, ext) {
					return append(r, "-frames:v", "1", "-update", "1")
				}
				return append(r, "-vn")
			})
		},
	}
	addWriteFlags(cmd)
	addTimeFlags(cmd, "where the sound starts, or the time of the frame", "where the sound ends")
	return cmd
}

// mediaStream is one stream of a media file, as ffmpeg reports it.
type mediaStream struct {
	Index      int    `json:"index"`
	Kind       string `json:"kind"` // video, audio, subtitle, data or attachment
	Codec      string `json:"codec"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	SampleRate int    `json:"sample_rate,omitempty"`
	Channels   string `json:"channels,omitempty"`
}

type mediaShowOut struct {
	Format   string        `json:"format"`
	Duration *float64      `json:"duration_seconds"` // nil when ffmpeg does not know it
	Bitrate  int           `json:"bitrate_kbps"`
	Streams  []mediaStream `json:"streams"`
	Engine   engineUsed    `json:"engine"`
}

func (m mediaShowOut) Text() string {
	var b strings.Builder
	dur := "unknown"
	if m.Duration != nil {
		dur = strconv.FormatFloat(*m.Duration, 'f', 3, 64) + " s"
	}
	fmt.Fprintf(&b, "format:   %s\nduration: %s\nbitrate:  %d kbit/s\n", m.Format, dur, m.Bitrate)
	for _, s := range m.Streams {
		fmt.Fprintf(&b, "stream %d: %s %s", s.Index, s.Kind, s.Codec)
		if s.Width > 0 {
			fmt.Fprintf(&b, " %dx%d", s.Width, s.Height)
		}
		if s.SampleRate > 0 {
			fmt.Fprintf(&b, " %d Hz %s", s.SampleRate, s.Channels)
		}
		b.WriteString("\n")
	}
	return b.String() + "ffmpeg: " + out.SafeText(m.Engine.Path) + " (" + m.Engine.From + ")\n"
}

// showReportKeep is how much of ffmpeg's report video show reads.
const showReportKeep = 4 << 20

var (
	reInput    = regexp.MustCompile(`(?m)^Input #0, ([a-z0-9_]+)`)
	reDuration = regexp.MustCompile(`Duration: ([0-9]+):([0-9]{2}):([0-9]{2}(?:\.[0-9]+)?)`)
	reBitrate  = regexp.MustCompile(`Duration: [^\n]*bitrate: ([0-9]+) kb/s`)
	reStream   = regexp.MustCompile(`(?m)^\s*Stream #0:([0-9]+)[^:\n]*: (Video|Audio|Subtitle|Data|Attachment): ([A-Za-z0-9_]+)([^\n]*)`)
	reSize     = regexp.MustCompile(`, ([0-9]{1,5})x([0-9]{1,5})[ ,]`)
	reAudio    = regexp.MustCompile(`, ([0-9]{1,7}) Hz, ([a-z0-9.() ]{1,20}),`)
)

// parseMediaInfo reads the report ffmpeg prints about its input. ok is
// false when there is none, or when it lacks the Duration line or any
// stream (a report cut short). A Duration of N/A is a nil Duration.
func parseMediaInfo(s string) (m mediaShowOut, ok bool) {
	f := reInput.FindStringSubmatch(s)
	if f == nil || !strings.Contains(s, "Duration: ") {
		return m, false
	}
	m.Format, m.Streams = f[1], []mediaStream{}
	if d := reDuration.FindStringSubmatch(s); d != nil {
		h, _ := strconv.Atoi(d[1])
		mi, _ := strconv.Atoi(d[2])
		sec, _ := strconv.ParseFloat(d[3], 64)
		v := float64(h*3600+mi*60) + sec
		m.Duration = &v
	}
	if b := reBitrate.FindStringSubmatch(s); b != nil {
		m.Bitrate, _ = strconv.Atoi(b[1])
	}
	for _, st := range reStream.FindAllStringSubmatch(s, -1) {
		i, _ := strconv.Atoi(st[1])
		ms := mediaStream{Index: i, Kind: strings.ToLower(st[2]), Codec: st[3]}
		if z := reSize.FindStringSubmatch(st[4]); ms.Kind == "video" && z != nil {
			ms.Width, _ = strconv.Atoi(z[1])
			ms.Height, _ = strconv.Atoi(z[2])
		}
		if a := reAudio.FindStringSubmatch(st[4] + ","); ms.Kind == "audio" && a != nil {
			ms.SampleRate, _ = strconv.Atoi(a[1])
			ms.Channels = a[2]
		}
		m.Streams = append(m.Streams, ms)
	}
	return m, len(m.Streams) > 0
}

func videoShow() *cobra.Command {
	return &cobra.Command{
		Long: `Show the container format, length, bitrate and streams of a video or
audio file: the codec of each, the picture size of a video stream, the
sample rate and channels of a sound stream. It writes nothing.

` + ffmpegHelp,
		Example: `  toolips video show clip.mp4
  toolips video show talk.mp3 -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			src, err := mediaInput(args[0])
			if err != nil {
				return err
			}
			eng, err := findFFmpeg()
			if err != nil {
				return err
			}
			// ffmpeg with an input and no output reports the input, then
			// exits 1 because there is nothing to write.
			// Long metadata tags come before the streams, so this call keeps
			// far more of the report than the others.
			stderr, err := runFFmpegKeep(eng.Path, ffmpegArgs("info", src, nil, ""), showReportKeep)
			if handedOff(err) {
				return err
			}
			m, ok := parseMediaInfo(stderr)
			var fe *ffmpegError
			switch {
			case !ok && !reInput.MatchString(stderr) && errors.As(err, &fe):
				return ffmpegFailed(fe)
			case !ok:
				return out.E(out.CodeCommandFailed, "check that the input is a media file ffmpeg reads; a file with very long metadata may need its tags removed first",
					"ffmpeg's report of %s has no length line or no stream", args[0])
			}
			m.Engine = eng
			return done(cmd, m)
		},
	}
}
