package cli

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/imgx"
	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

func imageCompress() *cobra.Command {
	var quality int
	cmd := &cobra.Command{
		Long: `Make images smaller. A picture with transparent pixels is written as PNG, at
the best compression PNG has, so it keeps its transparency; any other picture
is written as JPEG at --quality. --to with a .jpg, .png or .gif name writes
that format; a JPEG of a transparent picture is on white.

A result that is not smaller than its input never takes its place, and the
result says "kept the original". Without --to, nothing is written for that
input. With --to, the file named gets the smaller of the two: a copy of the
input when --to names the input's format; otherwise the result, which says
it is larger.

--dry-run compresses each picture in memory, as the real run does, to say
whether the result would be smaller, so it takes as long and as much memory
as the real run; it writes nothing.`,
		Example: `  toolips image compress photo.jpg --to small.jpg
  toolips image compress photos --quality 60 --to-dir small`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if quality < 1 || quality > 100 {
				return out.Usage("--quality is %d; JPEG quality is 1 to 100", quality)
			}
			to, _ := outTarget(cmd)
			return runImageBatch(cmd, args, ".compressed", compressFormat, func(in, dest string, dry bool) (string, bool, error) {
				format, err := imgx.ExtFormat(dest)
				if err != nil {
					if format, err = compressFormat(in); err != nil {
						return "", false, err
					}
				}
				p, err := imgx.PlanCompress(in, format, quality, to != "")
				if err != nil {
					return "", false, err
				}
				if !dry {
					if err := p.Write(dest); err != nil {
						return "", false, err
					}
				}
				return compressNote(p, format, dry), p.Writes(), nil
			})
		},
	}
	cmd.Flags().IntVar(&quality, "quality", 75, "JPEG quality 1 to 100")
	addBatchFlags(cmd)
	return cmd
}

// compressNote is the note of one input of image compress: what the run
// did, or, with dry, what it would do.
func compressNote(p imgx.CompressPlan, format imgx.Format, dry bool) string {
	switch {
	case p.Copied && dry:
		return "would keep the original: compressing would not make it smaller, so the output would be a copy of it"
	case p.Copied:
		return "kept the original: compressing did not make it smaller, so the output is a copy of it"
	case p.Kept && dry:
		return "would keep the original: compressing would not make it smaller, so no file would be written"
	case p.Kept:
		return "kept the original: compressing did not make it smaller, so no file was written"
	case p.Larger && dry:
		return "would be larger than the input: " + string(format) + ", the format --to names, does not make this picture smaller"
	case p.Larger:
		return "larger than the input: " + string(format) + ", the format --to names, does not make this picture smaller"
	}
	return ""
}

// compressFormat is the format image compress writes for in without a --to
// that names one: PNG for a picture with transparent pixels, else JPEG.
func compressFormat(in string) (imgx.Format, error) {
	clear, err := imgx.HasTransparency(in)
	if err != nil {
		return "", err
	}
	if clear {
		return imgx.FormatPNG, nil
	}
	return imgx.FormatJPEG, nil
}

func imageResize() *cobra.Command {
	var width, height int
	cmd := &cobra.Command{
		Long: `Change the size of images. The picture keeps its shape when one side is
left out.
The result is at most 100 megapixels (10000x10000); a larger size is USAGE.`,
		Example: `  toolips image resize photo.jpg --width 800 --to small.jpg
  toolips image resize "*.png" --height 200 --to-dir thumbs`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if width < 0 || height < 0 {
				return out.Usage("--width and --height must be 0 or more")
			}
			if width == 0 && height == 0 {
				return out.Usage("set --width and/or --height")
			}
			// The flags alone can ask for more than the limit; the shape of
			// each input decides the rest, before its picture is made.
			if _, _, err := imgx.TargetSize(1, 1, max(width, 1), max(height, 1)); err != nil {
				return out.Usage("%v", err)
			}
			return runImageBatch(cmd, args, ".resized", nil, plain(func(in, dest string) error {
				img, format, err := imgx.Open(in)
				if err != nil {
					return err
				}
				if f, err := imgx.ExtFormat(dest); err == nil {
					format = f
				}
				resized, err := imgx.Resize(img, width, height)
				if err != nil {
					return err
				}
				return imgx.Save(dest, resized, format)
			}))
		},
	}
	cmd.Flags().IntVar(&width, "width", 0, "target width (0 keeps the shape)")
	cmd.Flags().IntVar(&height, "height", 0, "target height (0 keeps the shape)")
	addBatchFlags(cmd)
	return cmd
}

func imageConvert() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Long: `Save images as jpg, png or gif. The format is the extension of --to; with
--to-dir, or when --to has no known extension, --format says it (default png).
WebP, BMP and TIFF are read but not written; HEIC and AVIF are neither.`,
		Example: `  toolips image convert photo.webp --to photo.jpg
  toolips image convert photos --format png --to-dir png`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			to, _ := outTarget(cmd)
			fmtOut, err := convertFormat(to, format)
			if err != nil {
				return err
			}
			return runImageBatch(cmd, args, ".converted", func(string) (imgx.Format, error) { return fmtOut, nil }, plain(func(in, dest string) error {
				img, _, err := imgx.Open(in)
				if err != nil {
					return err
				}
				return imgx.Save(dest, img, fmtOut)
			}))
		},
	}
	cmd.Flags().StringVar(&format, "format", "", flagDict["format"].usage+": jpg, png or gif (default png)")
	addBatchFlags(cmd)
	return cmd
}

// convertFormat is the format to write: the extension of --to, else
// --format, else png. Both given and in conflict is a USAGE error.
func convertFormat(to, format string) (imgx.Format, error) {
	var fromExt, fromFlag imgx.Format
	if to != "" {
		f, err := imgx.ExtFormat(to)
		if err != nil && format == "" {
			if err := refuseFormat(to); err != nil {
				return "", err
			}
			return "", out.Usage("%s has no extension that names jpg, png or gif; add one, or use --format", to)
		}
		fromExt = f
	}
	if format != "" {
		f, err := imgx.ParseFormat(format)
		if err != nil {
			return "", out.Usage("%v", err)
		}
		fromFlag = f
	}
	switch {
	case fromExt != "" && fromFlag != "" && fromExt != fromFlag:
		return "", out.Usage("--to %s says %s but --format says %s; use one of them", to, fromExt, fromFlag)
	case fromExt != "":
		return fromExt, nil
	case fromFlag != "":
		return fromFlag, nil
	}
	return imgx.FormatPNG, nil
}

// refuseFormat stops a --to whose extension names a picture format that
// toolips does not write.
func refuseFormat(to string) error {
	if why := imgx.NotWritten(filepath.Ext(to)); why != "" {
		return out.Usage("%s: %s", to, why).WithHint("give --to a name that ends in .jpg, .png or .gif")
	}
	return nil
}

func imageCrop() *cobra.Command {
	var x, y, w, h int
	cmd := &cobra.Command{
		Example: `  toolips image crop photo.jpg --x 100 --y 50 --width 640 --height 480 --to part.jpg`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if w <= 0 || h <= 0 {
				return out.Usage("--width and --height must be positive")
			}
			return runImageBatch(cmd, args, ".cropped", nil, plain(func(in, dest string) error {
				img, format, err := imgx.Open(in)
				if err != nil {
					return err
				}
				cropped, err := imgx.Crop(img, x, y, w, h)
				if err != nil {
					return err
				}
				if f, err := imgx.ExtFormat(dest); err == nil {
					format = f
				}
				return imgx.Save(dest, cropped, format)
			}))
		},
	}
	cmd.Flags().IntVar(&x, "x", 0, "left")
	cmd.Flags().IntVar(&y, "y", 0, "top")
	cmd.Flags().IntVar(&w, "width", 0, "crop width")
	cmd.Flags().IntVar(&h, "height", 0, "crop height")
	addBatchFlags(cmd)
	return cmd
}

func imageRotate() *cobra.Command {
	var degrees int
	cmd := &cobra.Command{
		Example: `  toolips image rotate photo.jpg --degrees 90 --to upright.jpg`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runImageBatch(cmd, args, ".rotated", nil, plain(func(in, dest string) error {
				img, format, err := imgx.Open(in)
				if err != nil {
					return err
				}
				rot, err := imgx.Rotate(img, degrees)
				if err != nil {
					return err
				}
				if f, err := imgx.ExtFormat(dest); err == nil {
					format = f
				}
				return imgx.Save(dest, rot, format)
			}))
		},
	}
	addDegrees(cmd, &degrees)
	addBatchFlags(cmd)
	return cmd
}

func imageEdit() *cobra.Command {
	var watermark string
	var gray bool
	cmd := &cobra.Command{
		Long: `Make one or more changes in one run. The changes apply in the order of the
flags below: --watermark, then --grayscale.`,
		Example: `  toolips image edit photo.jpg --watermark "(c) Example" --to marked.jpg
  toolips image edit photos --grayscale --to-dir gray`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if watermark == "" && !gray {
				return out.Usage("give at least one change: --watermark or --grayscale")
			}
			return runImageBatch(cmd, args, ".edited", nil, plain(func(in, dest string) error {
				img, format, err := imgx.Open(in)
				if err != nil {
					return err
				}
				if f, err := imgx.ExtFormat(dest); err == nil {
					format = f
				}
				if watermark != "" {
					img = imgx.Watermark(img, watermark)
				}
				if gray {
					img = imgx.Grayscale(img)
				}
				return imgx.Save(dest, img, format)
			}))
		},
	}
	cmd.Flags().SortFlags = false
	cmd.Flags().StringVar(&watermark, "watermark", "", "draw this text as a watermark")
	cmd.Flags().BoolVar(&gray, "grayscale", false, "make the image gray")
	addBatchFlags(cmd)
	return cmd
}

// imageErr turns an error of an image command into the error it answers
// with: a result over the size limit is USAGE; then what classify knows (in
// is the file the command reads); an empty file is IMAGE_INVALID; a format
// the command does not take is FORMAT_UNSUPPORTED; anything else is a
// damaged picture, IMAGE_INVALID.
func imageErr(in string, err error) *out.Error {
	if errors.Is(err, imgx.ErrTooLarge) {
		return out.E(out.CodeUsage, "choose a smaller --width or --height", "%s: %v", in, err)
	}
	if e, ok := classify(err, in); ok {
		return e
	}
	if st, serr := os.Stat(in); serr == nil && st.Size() == 0 {
		return out.E(out.CodeImageInvalid, "check the input image", "%s is empty", in)
	}
	var ue *imgx.UnsupportedError
	if errors.Is(err, image.ErrFormat) || errors.As(err, &ue) {
		return out.E(out.CodeFormatNotSupp, "pass jpg, png, gif, webp, bmp or tiff; strip takes jpg and png", "%s: %v", in, err)
	}
	return out.E(out.CodeImageInvalid, "check the input image and the flags", "%s: %v", in, err)
}

// foldsCase says whether the file systems of this system ignore the case of
// names by default (macOS and Windows): there Photo.png and photo.png are
// one file.
var foldsCase = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

// outputSet is the files the inputs of a batch will write, to find two
// inputs that would write one file under two names.
type outputSet struct {
	byKey    map[string]string // outputKey -> the input that writes it
	existing []existingOutput
}

type existingOutput struct {
	info os.FileInfo
	in   string
}

// claim records that in writes dest. When an earlier input writes the same
// file it returns that input and false: the same path once its folder's
// links are resolved (and its case folded where foldsCase), or, for an
// output that exists, the same file by os.SameFile (a hard link).
func (s *outputSet) claim(dest, in string) (string, bool) {
	if s.byKey == nil {
		s.byKey = map[string]string{}
	}
	key := outputKey(dest)
	if other, ok := s.byKey[key]; ok {
		return other, false
	}
	if info, err := os.Stat(dest); err == nil {
		for _, e := range s.existing {
			if os.SameFile(e.info, info) {
				return e.in, false
			}
		}
		s.existing = append(s.existing, existingOutput{info, in})
	}
	s.byKey[key] = in
	return "", true
}

// outputKey is the file that the path p names, as far as the path tells:
// absolute and clean, with the links of its folder resolved, and in lower
// case where foldsCase.
func outputKey(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	dir, base := filepath.Split(p)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	key := filepath.Join(dir, base)
	if foldsCase {
		key = strings.ToLower(key)
	}
	return key
}

// imageStep writes the output dest of the input in. It returns a note for
// that input's result ("" for none), and whether it wrote dest. With dry
// (--dry-run) it writes nothing and says what it would do.
type imageStep func(in, dest string, dry bool) (note string, wrote bool, err error)

// plain is an imageStep that always writes dest, with no note.
func plain(fn func(in, dest string) error) imageStep {
	return func(in, dest string, dry bool) (string, bool, error) {
		if dry {
			return "", true, nil
		}
		return "", true, fn(in, dest)
	}
}

// runImageBatch runs fn on every input, one result each: an input that
// fails does not stop the others. What can stop the whole run is decided
// before anything is written: --to with several inputs, an output that
// exists without --overwrite, an output that is one of the files the run
// reads (a file of the folder or the glob, also with --overwrite), two
// inputs that would write one file, and the --yes needed to replace more
// than three files.
func runImageBatch(cmd *cobra.Command, args []string, suffix string, outFormat func(in string) (imgx.Format, error), fn imageStep) error {
	ins := expandInputs(args, isImagePath, "images", "pass image files (jpg, png, gif, webp, bmp, tiff), a folder, or a glob")
	outPath, outDir := outTarget(cmd)
	if outPath != "" && outDir != "" {
		return out.Usage("--to and --to-dir both name the output; give one")
	}
	if len(ins) > 1 && outPath != "" {
		return out.Usage("--to is for a single file; use --to-dir for many")
	}
	// image convert --format names the format whatever the name of --to is.
	if format, _ := cmd.Flags().GetString("format"); format == "" {
		if err := refuseFormat(outPath); err != nil {
			return err
		}
	}
	rs := newResults(cmd, paths(ins))
	read := readFiles(ins)
	dests := make([]string, len(ins))
	var outs outputSet
	replaced := 0
	for i, in := range ins {
		if in.err != nil {
			rs[i].Error = in.err
			continue
		}
		dest, err := resolveImageOut(in.path, outPath, outDir, suffix, outFormat)
		if err != nil {
			rs[i].Error = imageErr(in.path, err)
			continue
		}
		if err := refuseReadFile(dest, read); err != nil {
			return err
		}
		if other, ok := outs.claim(dest, in.path); !ok {
			return out.Usage("%s and %s would both write %s", other, in.path, dest).
				WithHint("give them separate runs with --to-dir")
		}
		if err := refuseOverwrite(cmd, dest); err != nil {
			return err
		}
		if _, err := os.Lstat(dest); err == nil {
			replaced++
		}
		dests[i] = dest
	}
	if replaced > 0 {
		where := outDir
		if where == "" {
			where = filepath.Dir(dests[slices.IndexFunc(dests, func(d string) bool { return d != "" })])
		}
		if err := confirmReplace(cmd, replaced, where); err != nil {
			return err
		}
	}
	var written []string
	for i, in := range ins {
		if rs[i].Error != nil {
			continue
		}
		rs[i].OK = true
		note, wrote, err := fn(in.path, dests[i], g.dryRun)
		if err != nil {
			rs[i].OK, rs[i].Error = false, imageErr(in.path, err)
			continue
		}
		rs[i].Note = note
		if !wrote {
			continue
		}
		rs[i].Output = dests[i]
		written = append(written, dests[i])
	}
	note := ""
	if g.dryRun {
		note = "would write " + strconv.Itoa(len(written)) + " files"
		if len(written) == 1 {
			note = "would write 1 file"
		}
	}
	return finish(cmd, batchOut{filesOut: newFilesOut(nonNil(written), note), Results: rs}, rs)
}

// readFiles is the files a batch reads: the inputs that exist.
func readFiles(ins []input) []os.FileInfo {
	var read []os.FileInfo
	for _, in := range ins {
		if in.err != nil {
			continue
		}
		if st, err := os.Stat(in.path); err == nil {
			read = append(read, st)
		}
	}
	return read
}

// refuseReadFile stops a batch whose output dest is one of the files it
// reads, by os.SameFile (so also under another name or a link). An input is
// never replaced, also with --overwrite.
func refuseReadFile(dest string, read []os.FileInfo) error {
	st, err := os.Stat(dest)
	if err != nil {
		return nil
	}
	for _, r := range read {
		if os.SameFile(r, st) {
			return out.E(out.CodeUsage, "choose another --to or --to-dir, or leave that file out of the inputs; an input is never replaced",
				"%s is an input of this run and would be one of its outputs", dest)
		}
	}
	return nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func resolveImageOut(in, outPath, outDir, suffix string, outFormat func(string) (imgx.Format, error)) (string, error) {
	if outPath != "" {
		return outPath, nil
	}
	var format imgx.Format
	var err error
	if outFormat != nil {
		if format, err = outFormat(in); err != nil {
			return "", err
		}
	} else {
		format, err = imgx.ExtFormat(in)
		if err != nil {
			_, format, err = imgx.Open(in)
			if err != nil {
				return "", err
			}
			format = imgx.Writable(format)
		}
	}
	name := filepath.Base(imgx.DefaultOut(filepath.Base(in), suffix, format))
	if outDir != "" {
		return filepath.Join(outDir, name), nil
	}
	return filepath.Join(filepath.Dir(in), name), nil
}

func isImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func imageStrip() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Remove EXIF, GPS and other metadata from JPG and PNG images.

The picture itself is copied byte for byte, so it loses no quality. A JPG
keeps only its EXIF orientation, so a phone photo stays upright, and only
its first picture: a second one that a phone stores after it (a depth or
gain map, the video of a motion photo) is left out. Other formats are
refused: convert them to JPG or PNG first.

Each result names what was removed in its note, such as "removed exif, xmp"
(exif, xmp, iptc, comment, mpf for JPG; exif, text, time for PNG).`,
		Example: `  toolips image strip photo.jpg --to clean.jpg
  toolips image strip photos --to-dir clean`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runImageBatch(cmd, args, ".stripped", nil, func(in, dest string, dry bool) (string, bool, error) {
				if dry {
					return "", true, nil
				}
				res, err := imgx.Strip(in, dest)
				if err != nil {
					return "", true, err
				}
				if len(res.Removed) == 0 {
					return "no metadata found", true, nil
				}
				return "removed " + strings.Join(res.Removed, ", "), true, nil
			})
		},
	}
	addBatchFlags(cmd)
	return cmd
}

// mergeInputs expands the folders and globs of image merge, each argument on
// its own so that a file named twice stays twice, and stops at the first
// input that cannot be used: merge writes one PDF from all of them.
func mergeInputs(args []string) ([]string, error) {
	var files []string
	for _, arg := range args {
		for _, in := range expandInputs([]string{arg}, isImagePath, "images", "pass image files (jpg, png, gif, webp, bmp, tiff), a folder, or a glob") {
			if in.err != nil {
				return nil, in.err
			}
			files = append(files, in.path)
		}
	}
	return files, nil
}

// fromImage builds the PDF of image merge; tests replace it.
var fromImage = pdfx.FromImage

func imageMerge() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Put the images into one PDF, one image on each page, in the order given.
A folder or a quoted glob gives its images in name order; a file named twice
is put in twice. To split a PDF again, use "toolips document pdf split".`,
		Example: `  toolips image merge page1.jpg page2.jpg --to scan.pdf
  toolips image merge "scans/*.png" --to scan.pdf`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := mergeInputs(args)
			if err != nil {
				return err
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = "images.pdf"
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, ""))
			}
			if err := fromImage(cmd.Context(), args, outPath); err != nil {
				if e, ok := classify(err, args...); ok {
					return e
				}
				if errors.Is(err, pdfx.ErrStructure) {
					return out.E(out.CodeCommandFailed, "check that the images open elsewhere; if they do, report it as a bug in Toolips", "the PDF library failed while it put the images into a PDF")
				}
				return out.E(out.CodeImageInvalid, "check the input images", "%v", err)
			}
			return done(cmd, newFilesOut([]string{outPath}, ""))
		},
	}
	addWriteFlags(cmd)
	return cmd
}
