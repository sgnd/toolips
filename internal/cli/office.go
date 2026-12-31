package cli

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

// The Office commands that run LibreOffice (soffice). Each run gets a new
// private profile in which macros and link updates are off, the import
// filter is fixed by the input's extension (so a renamed file is not read
// as another format), and soffice writes only into a private folder beside
// the output.

const officeHelp = `This command runs LibreOffice: the copy Toolips installed and checked
with ` + "`toolips engine install libreoffice`" + `, else soffice on PATH; the
answer names which ran. Without either it is ENGINE_MISSING (exit 3) and
nothing is downloaded. LibreOffice runs headless with a new empty profile
for each run: macros never run, and links to other files or to the network
are not loaded. The input is read with the filter of its extension only. A
file LibreOffice cannot read or write is COMMAND_FAILED (exit 1). The output
appears whole or not at all.`

// officeFilters are the LibreOffice import filters by input extension.
type officeFilters map[string]string

var (
	wordIn  = officeFilters{".docx": "MS Word 2007 XML", ".doc": "MS Word 97", ".odt": "writer8", ".rtf": "Rich Text Format"}
	sheetIn = officeFilters{".xlsx": "Calc MS Excel 2007 XML", ".xls": "MS Excel 97", ".ods": "calc8"}
	slideIn = officeFilters{".pptx": "Impress MS PowerPoint 2007 XML", ".ppt": "MS PowerPoint 97", ".odp": "impress8"}
	pdfIn   = officeFilters{".pdf": "writer_pdf_import"}
)

func (f officeFilters) exts() string {
	var e []string
	for k := range f {
		e = append(e, k)
	}
	sort.Strings(e)
	return strings.Join(e, ", ")
}

// officeOut maps an output extension to soffice's --convert-to value.
var officeOut = map[string]string{
	".pdf": "pdf", ".docx": "docx:MS Word 2007 XML", ".odt": "odt", ".rtf": "rtf",
	".xlsx": "xlsx", ".ods": "ods", ".pptx": "pptx", ".odp": "odp",
}

// officeProfile is the registry of the private profile: macros off, no
// link updates, linked content from untrusted places blocked. In the
// LibreOffice schema Writer's Content/Update/Link 2 and Calc's 1 both mean
// "never".
const officeProfile = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="DisableMacrosExecution" oor:op="fuse"><value>true</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="MacroSecurityLevel" oor:op="fuse"><value>3</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="BlockUntrustedRefererLinks" oor:op="fuse"><value>true</value></prop></item>
<item oor:path="/org.openoffice.Office.Writer/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>2</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>1</value></prop></item>
</oor:items>
`

// fileURL is the file: URL of an absolute path. soffice reads a URL as
// itself, so a name that starts with "-" stays a file.
func fileURL(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x on Windows
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// newOfficeProfile makes the private profile folder of one run and returns
// soffice's argument for it and the function that removes it.
func newOfficeProfile() (string, func(), error) {
	dir, err := os.MkdirTemp("", "toolips-office-")
	if err != nil {
		return "", nil, err
	}
	drop := func() { _ = os.RemoveAll(dir) }
	user := filepath.Join(dir, "user")
	if err = os.Mkdir(user, 0o700); err == nil {
		err = os.WriteFile(filepath.Join(user, "registrymodifications.xcu"), []byte(officeProfile), 0o600)
	}
	if err != nil {
		drop()
		return "", nil, err
	}
	return "-env:UserInstallation=" + fileURL(dir), drop, nil
}

// sofficeArgs is every soffice argument list of a conversion.
func sofficeArgs(profile, filter, convertTo, outDir, src string) []string {
	return []string{profile, "--headless", "--invisible", "--norestore", "--nologo", "--nodefault",
		"--nolockcheck", "--nofirststartwizard", "--infilter=" + filter, "--convert-to", convertTo,
		"--outdir", outDir, fileURL(src)}
}

// officeConvert writes in to the --to file through LibreOffice. The input
// extension picks the import filter; the --to extension must be in outs.
func officeConvert(cmd *cobra.Command, in string, ins officeFilters, outs []string) error {
	filter, ok := ins[strings.ToLower(filepath.Ext(in))]
	if !ok {
		return out.Usage("the input must end in %s", ins.exts())
	}
	to, _ := outTarget(cmd)
	ext := strings.ToLower(filepath.Ext(to))
	if to == "" || !slices.Contains(outs, ext) {
		return out.Usage("--to must name a file ending in %s", strings.Join(outs, ", "))
	}
	src, err := mediaInput(in)
	if err != nil {
		return err
	}
	if err := refuseOverwrite(cmd, to); err != nil {
		return err
	}
	eng, err := findEngine("libreoffice")
	if err != nil {
		return err
	}
	res := officeConvertOut{filesOut: newFilesOut([]string{to}, ""), Engine: eng}
	if g.dryRun {
		return done(cmd, res)
	}
	profile, drop, err := newOfficeProfile()
	if err != nil {
		return writeFailed(to, err)
	}
	defer drop()
	err = filex.Stage(to, func(tmp string) error {
		outDir := filepath.Dir(tmp)
		if _, err := runFFmpeg(eng.Path, sofficeArgs(profile, filter, officeOut[ext], outDir, src)); err != nil {
			return err
		}
		made := filepath.Join(outDir, strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))+ext)
		if st, err := os.Stat(made); err != nil || st.Size() == 0 {
			return &ffmpegError{last: "LibreOffice wrote no " + ext + " file"}
		}
		return os.Rename(made, tmp)
	})
	var fe *ffmpegError
	switch {
	case handedOff(err):
		return err
	case errors.As(err, &fe):
		return out.E(out.CodeCommandFailed, "check that the input opens in LibreOffice", "libreoffice: %s", fe.last)
	case err != nil:
		return writeFailed(to, err)
	}
	return done(cmd, res)
}

type officeConvertOut struct {
	filesOut
	Engine engineUsed `json:"engine"`
}

func (m officeConvertOut) Text() string {
	return m.filesOut.Text() + "libreoffice: " + out.SafeText(m.Engine.Path) + " (" + m.Engine.From + ")\n"
}

func officeCommand(what, example string, ins officeFilters, outs []string, note string) func() *cobra.Command {
	return func() *cobra.Command {
		cmd := &cobra.Command{
			Long: "Convert " + what + " (" + ins.exts() + ") to the format of the --to\nextension: " +
				strings.Join(outs, ", ") + "." + note + "\n\n" + officeHelp,
			Example: example,
			Args:    cobra.ExactArgs(1),
			RunE:    func(cmd *cobra.Command, args []string) error { return officeConvert(cmd, args[0], ins, outs) },
		}
		addWriteFlags(cmd)
		return cmd
	}
}

var (
	wordConvert  = officeCommand("a text document", `  toolips document word convert report.docx --to report.pdf`, wordIn, []string{".pdf", ".docx", ".odt", ".rtf"}, "")
	sheetConvert = officeCommand("a spreadsheet", `  toolips document sheet convert book.xlsx --to book.pdf`, sheetIn, []string{".pdf", ".xlsx", ".ods"}, " A PDF holds every sheet.")
	slideConvert = officeCommand("a presentation", `  toolips document slide convert deck.pptx --to deck.pdf`, slideIn, []string{".pdf", ".pptx", ".odp"}, " A PDF has one page per slide.")
	pdfConvert   = officeCommand("a PDF", `  toolips document pdf convert report.pdf --to report.docx`, pdfIn, []string{".docx", ".odt"},
		"\nLibreOffice reads each page as positioned text boxes and pictures: the\nresult looks like the PDF but is hard to edit, and a scanned page stays a\npicture.")
)
