package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Every ffmpeg command builds the same argument list: both whitelists before
// -i, the input as a file: path (a name starting with "-" stays a file), the
// command's own options, then -y and the staged output.
func TestMediaEditArgumentList(t *testing.T) {
	noFFmpeg(t)
	fakeFFmpeg(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "-y.mov"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "-y.mov")
	t.Chdir(dir)
	for _, c := range []struct {
		args  []string
		ext   string
		extra []string
	}{
		{[]string{"video", "compress"}, ".mp4", []string{"-c:v", "libx264", "-preset", "medium", "-crf", "26", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart"}},
		{[]string{"video", "compress", "--crf", "30"}, ".mkv", []string{"-c:v", "libx264", "-preset", "medium", "-crf", "30", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k"}},
		{[]string{"audio", "compress", "--bitrate", "64"}, ".mp3", []string{"-vn", "-b:a", "64k"}},
		{[]string{"video", "trim", "--start", "1:30", "--end", "95.5"}, ".mp4", []string{"-ss", "90.000", "-to", "95.500"}},
		{[]string{"video", "trim", "--end", "2"}, ".webm", []string{"-to", "2.000"}},
		{[]string{"audio", "trim", "--start", "01:00:01"}, ".wav", []string{"-ss", "3601.000", "-vn"}},
		{[]string{"video", "extract"}, ".mp3", []string{"-vn"}},
		{[]string{"video", "extract", "--start", "3", "--end", "4"}, ".flac", []string{"-ss", "3.000", "-to", "4.000", "-vn"}},
		{[]string{"video", "extract", "--start", "2.5"}, ".png", []string{"-ss", "2.500", "-frames:v", "1", "-update", "1"}},
	} {
		to := filepath.Join(dir, "out"+c.ext)
		_ = os.Remove(to)
		args := append(append([]string{}, c.args...), "--to", to, "-o", "json", "--", "-y.mov")
		if code, env := runFailure(t, args); code != 0 {
			t.Fatalf("%v: exit %d, %v", c.args, code, env)
		}
		b, _ := os.ReadFile(to)
		got := strings.Fields(string(b))
		want := append([]string{"-hide_banner", "-nostdin", "-loglevel", "error",
			"-protocol_whitelist", "file", "-format_whitelist", mediaFormats, "-i", "file:" + in}, c.extra...)
		want = append(want, "-y")
		if len(got) != len(want)+1 || strings.Join(got[:len(want)], " ") != strings.Join(want, " ") || !strings.HasPrefix(got[len(want)], "file:") {
			t.Errorf("%v: ffmpeg got\n%q\nwant\n%q then file:<staged output>", c.args, got, want)
		}
	}
}

// Wrong flags are USAGE errors before ffmpeg is looked for.
func TestMediaEditUsage(t *testing.T) {
	noFFmpeg(t)
	in := writeText(t, "a.mov", "x")
	dir := t.TempDir()
	for _, args := range [][]string{
		{"video", "compress", in, "--to", filepath.Join(dir, "a.webm")},
		{"video", "compress", in, "--crf", "40", "--to", filepath.Join(dir, "a.mp4")},
		{"audio", "compress", in, "--bitrate", "8", "--to", filepath.Join(dir, "a.mp3")},
		{"audio", "compress", in, "--to", filepath.Join(dir, "a.wav")},
		{"video", "trim", in, "--to", filepath.Join(dir, "a.mp4")},
		{"video", "trim", in, "--start", "5", "--end", "5", "--to", filepath.Join(dir, "a.mp4")},
		{"video", "trim", in, "--start", "-i", "--to", filepath.Join(dir, "a.mp4")},
		{"audio", "trim", in, "--start", "1:75", "--to", filepath.Join(dir, "a.mp3")},
		{"audio", "trim", in, "--start", "1e3", "--to", filepath.Join(dir, "a.mp3")},
		{"audio", "trim", in, "--end", "1:2:3:4", "--to", filepath.Join(dir, "a.mp3")},
		{"video", "extract", in, "--end", "3", "--to", filepath.Join(dir, "a.png")},
		{"video", "extract", in, "--to", filepath.Join(dir, "a.gif")},
	} {
		if code, env := runFailure(t, append(args, "-o", "json")); code != 2 || errCode(env) != "USAGE" {
			t.Errorf("%v: exit %d, %v", args[1:], code, env)
		}
	}
}

func TestMediaEditNeedsFFmpeg(t *testing.T) {
	noFFmpeg(t)
	in := writeText(t, "a.mov", "x")
	dir := t.TempDir()
	for _, args := range [][]string{
		{"video", "compress", in, "--to", filepath.Join(dir, "a.mp4")},
		{"video", "trim", in, "--start", "1", "--to", filepath.Join(dir, "a.mp4")},
		{"video", "extract", in, "--to", filepath.Join(dir, "a.mp3")},
		{"video", "show", in},
		{"audio", "compress", in, "--to", filepath.Join(dir, "a.mp3")},
		{"audio", "trim", in, "--end", "1", "--to", filepath.Join(dir, "a.mp3")},
		{"engine", "test", "ffmpeg"},
	} {
		code, env := runFailure(t, append(args, "-o", "json"))
		hint, _ := env["error"].(map[string]any)["hint"].(string)
		if code != 3 || errCode(env) != "ENGINE_MISSING" || !strings.Contains(hint, "`toolips engine install ffmpeg`") {
			t.Errorf("%v: exit %d, %v", args[:2], code, env)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a refused command wrote %v", entries)
	}
}

const ffmpegReport = `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'file:/tmp/a.mov':
  Metadata:
    major_brand     : isom
  Duration: 00:01:05.50, start: 0.000000, bitrate: 812 kb/s
  Stream #0:0[0x1](und): Video: h264 (High) (avc1 / 0x31637661), yuv420p(progressive), 1280x720 [SAR 1:1 DAR 16:9], 680 kb/s, 25 fps, 25 tbr, 12800 tbn (default)
  Stream #0:1[0x2](und): Audio: aac (LC) (mp4a / 0x6134706D), 44100 Hz, stereo, fltp, 128 kb/s (default)
At least one output file must be specified
`

func TestParseMediaInfo(t *testing.T) {
	m, ok := parseMediaInfo(ffmpegReport)
	if !ok || m.Format != "mov" || m.Duration == nil || *m.Duration != 65.5 || m.Bitrate != 812 || len(m.Streams) != 2 {
		t.Fatalf("got %+v, %v", m, ok)
	}
	v, a := m.Streams[0], m.Streams[1]
	if v.Kind != "video" || v.Codec != "h264" || v.Width != 1280 || v.Height != 720 {
		t.Errorf("video stream %+v", v)
	}
	if a.Kind != "audio" || a.Codec != "aac" || a.SampleRate != 44100 || a.Channels != "stereo" {
		t.Errorf("audio stream %+v", a)
	}
	if _, ok := parseMediaInfo("file:/tmp/a.mov: Invalid data found when processing input\n"); ok {
		t.Error("an error was read as a report")
	}
	// A report cut before its streams, or before its length line, is no report.
	cut := ffmpegReport[:strings.Index(ffmpegReport, "  Stream")]
	if _, ok := parseMediaInfo(cut); ok {
		t.Error("a report without streams was read")
	}
	if _, ok := parseMediaInfo(ffmpegReport[:strings.Index(ffmpegReport, "  Duration")]); ok {
		t.Error("a report without its length line was read")
	}
	// An unknown length is unknown, not 0.
	na := strings.Replace(ffmpegReport, "Duration: 00:01:05.50", "Duration: N/A", 1)
	if m, ok := parseMediaInfo(na); !ok || m.Duration != nil || !strings.Contains(m.Text(), "duration: unknown") {
		t.Errorf("N/A length: %+v, %v", m, ok)
	}
}

// scriptFFmpeg puts on PATH an ffmpeg that runs body and records its
// arguments in the file it returns.
func scriptFFmpeg(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake ffmpeg is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	script := "#!/bin/sh\necho \"$@\" > '" + log + "'\n" + body
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func TestVideoShowReadsTheReport(t *testing.T) {
	noFFmpeg(t)
	report := filepath.Join(t.TempDir(), "report")
	_ = os.WriteFile(report, []byte(ffmpegReport), 0o600)
	log := scriptFFmpeg(t, "/bin/cat '"+report+"' >&2\nexit 1\n")
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "-x.mov"), []byte("x"), 0o600)
	t.Chdir(dir)
	code, env := runFailure(t, []string{"video", "show", "-o", "json", "--", "-x.mov"})
	data, _ := env["data"].(map[string]any)
	if code != 0 || data["format"] != "mov" || data["duration_seconds"] != 65.5 {
		t.Fatalf("exit %d, %v", code, env)
	}
	if eng, _ := data["engine"].(map[string]any); eng["from"] != "path" {
		t.Errorf("the answer does not name the ffmpeg that ran: %v", data)
	}
	b, _ := os.ReadFile(log)
	want := "-hide_banner -nostdin -loglevel info -protocol_whitelist file -format_whitelist " + mediaFormats + " -i file:" + filepath.Join(dir, "-x.mov")
	if got := strings.TrimSpace(string(b)); got != want {
		t.Errorf("ffmpeg got %q, want %q", got, want)
	}
	// A report without streams is COMMAND_FAILED, never an empty answer.
	cut := filepath.Join(t.TempDir(), "cut")
	_ = os.WriteFile(cut, []byte(ffmpegReport[:strings.Index(ffmpegReport, "  Stream")]), 0o600)
	scriptFFmpeg(t, "/bin/cat '"+cut+"' >&2\nexit 1\n")
	if code, env := runFailure(t, []string{"video", "show", "-o", "json", "--", "-x.mov"}); code != 1 || errCode(env) != "COMMAND_FAILED" {
		t.Errorf("report without streams: exit %d, %v", code, env)
	}
	// An unknown length is null in JSON.
	na := filepath.Join(t.TempDir(), "na")
	_ = os.WriteFile(na, []byte(strings.Replace(ffmpegReport, "Duration: 00:01:05.50", "Duration: N/A", 1)), 0o600)
	scriptFFmpeg(t, "/bin/cat '"+na+"' >&2\nexit 1\n")
	code, env = runFailure(t, []string{"video", "show", "-o", "json", "--", "-x.mov"})
	if d, has := env["data"].(map[string]any)["duration_seconds"]; code != 0 || !has || d != nil {
		t.Errorf("N/A length: exit %d, %v", code, env)
	}
	// A file ffmpeg cannot read is COMMAND_FAILED with its last line.
	scriptFFmpeg(t, "echo 'Invalid data found when processing input' >&2\nexit 1\n")
	if code, env := runFailure(t, []string{"video", "show", "-o", "json", "--", "-x.mov"}); code != 1 || errCode(env) != "COMMAND_FAILED" {
		t.Errorf("unreadable: exit %d, %v", code, env)
	}
}

func TestEngineTest(t *testing.T) {
	noFFmpeg(t)
	log := scriptFFmpeg(t, "echo 'ffmpeg version 9.1 Copyright'\necho 'built with clang'\n")
	code, env := runFailure(t, []string{"engine", "test", "ffmpeg", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if code != 0 || data["version"] != "ffmpeg version 9.1 Copyright" || data["from"] != "path" || data["pinned"] != "9.1" {
		t.Fatalf("exit %d, %v", code, env)
	}
	if b, _ := os.ReadFile(log); strings.TrimSpace(string(b)) != "-hide_banner -version" {
		t.Errorf("ffmpeg got %q", b)
	}
	scriptFFmpeg(t, "exit 1\n")
	if code, env := runFailure(t, []string{"engine", "test", "ffmpeg", "-o", "json"}); code != 1 || errCode(env) != "COMMAND_FAILED" {
		t.Errorf("broken ffmpeg: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"engine", "test", "nope", "-o", "json"}); code != 2 || errCode(env) != "USAGE" {
		t.Errorf("unknown engine: exit %d, %v", code, env)
	}
}

// With a real ffmpeg, each command writes a file that ffmpeg reads back.
func TestMediaEditWithRealFFmpeg(t *testing.T) {
	path := os.Getenv("PATH")
	noFFmpeg(t)
	t.Setenv("PATH", path)
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg on this machine")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "clip.mp4")
	mk := exec.Command(bin, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=10:duration=3",
		"-f", "lavfi", "-i", "sine=duration=3", "-shortest", "-pix_fmt", "yuv420p", src)
	if b, err := mk.CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg cannot make the test clip: %v %s", err, b)
	}
	for _, c := range [][]string{
		{"video", "compress", src, "--crf", "32", "--to", filepath.Join(dir, "small.mp4")},
		{"video", "trim", src, "--start", "1", "--end", "2", "--to", filepath.Join(dir, "part.mp4")},
		{"video", "extract", src, "--to", filepath.Join(dir, "sound.wav")},
		{"video", "extract", src, "--start", "1", "--to", filepath.Join(dir, "frame.png")},
		{"audio", "trim", filepath.Join(dir, "sound.wav"), "--end", "1", "--to", filepath.Join(dir, "part.wav")},
		{"audio", "compress", filepath.Join(dir, "sound.wav"), "--to", filepath.Join(dir, "small.mp3")},
	} {
		if code, env := runFailure(t, append(c, "-o", "json")); code != 0 {
			t.Errorf("%v: exit %d, %v", c[:2], code, env)
		}
	}
	code, env := runFailure(t, []string{"video", "show", filepath.Join(dir, "part.mp4"), "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if d, _ := data["duration_seconds"].(float64); code != 0 || d < 0.9 || d > 1.2 {
		t.Errorf("trimmed clip: exit %d, %v", code, env)
	}
	if streams, _ := data["streams"].([]any); len(streams) != 2 {
		t.Errorf("trimmed clip streams: %v", data)
	}
	// A clip whose metadata comment is far longer than 64 KiB is still read whole.
	long := filepath.Join(dir, "long.mp4")
	comment := strings.Repeat("a line of a long comment\n", 3000)
	mk = exec.Command(bin, "-hide_banner", "-loglevel", "error", "-i", src, "-c", "copy", "-metadata", "comment="+comment, long)
	if b, err := mk.CombinedOutput(); err != nil {
		t.Fatalf("making the long-tag clip: %v %s", err, b)
	}
	code, env = runFailure(t, []string{"video", "show", long, "-o", "json"})
	data, _ = env["data"].(map[string]any)
	if d, _ := data["duration_seconds"].(float64); code != 0 || d < 2.9 || d > 3.2 || len(data["streams"].([]any)) != 2 {
		t.Errorf("long-tag clip: exit %d, %v", code, data["duration_seconds"])
	}
	if code, env := runFailure(t, []string{"video", "show", filepath.Join(dir, "frame.png"), "-o", "json"}); code != 1 || errCode(env) != "COMMAND_FAILED" {
		t.Errorf("a picture is not a media file ffmpeg may read here: exit %d, %v", code, env)
	}
}
