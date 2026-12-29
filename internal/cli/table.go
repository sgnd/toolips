package cli

import (
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// The capability table is the one place that says what toolips can do. It
// builds the command tree, `toolips schema`, `toolips list`, the help and the
// completions; the tests walk it. A command is a row. Its path is
// TYPE [KIND] [AREA] VERB (spec: command structure, section 2).

// capability is one command of the tree.
type capability struct {
	Type  string // a type or a noun of toolips' own; empty for a built-in
	Kind  string
	Area  string
	Verb  string
	Use   string // the arguments after the verb, as help shows them
	Short string // an imperative verb phrase, sentence case, no full stop
	Batch int    // the planning batch of the spec
	Needs string // the engine or model the command needs; empty for none
	// Results says the command takes several inputs and answers one result
	// per input in data.results; one failure does not stop the others.
	Results bool
	// Experimental marks a command in its first minor release: its help
	// ends with experimentalHelp (README, section "Stability").
	Experimental bool
	Make         func() *cobra.Command
}

// words is the path of the command, one word per level.
func (c capability) words() []string {
	var w []string
	for _, s := range []string{c.Type, c.Kind, c.Area, c.Verb} {
		if s != "" {
			w = append(w, s)
		}
	}
	return w
}

func (c capability) path() string { return strings.Join(c.words(), " ") }

// resultsHelp ends the help of a command that takes several inputs.
const resultsHelp = `Each input gets its own result: data.results in JSON, one line in text. One
input that fails does not stop the others; the exit code is that of the first
input that failed.`

// experimentalHelp ends the help of every experimental command, word for
// word the same.
const experimentalHelp = `Experimental: this command works and is tested, but its flags, output and
error codes may still change before it is called stable.`

// maxDepth is the most words before INPUT; the build fails above it.
const maxDepth = 4

var caps []capability

// The rows are set in init: the commands of the table read the table.
func init() {
	caps = []capability{
		{Type: "document", Kind: "pdf", Verb: "merge", Use: "FILE FILE [FILE...]", Short: "Merge PDF files into one", Batch: 1, Make: pdfMerge},
		{Type: "document", Kind: "pdf", Verb: "split", Use: "FILE", Short: "Split a PDF into smaller files", Batch: 1, Make: pdfSplit},
		{Type: "document", Kind: "pdf", Verb: "compress", Use: "FILE", Short: "Make a PDF smaller", Batch: 1, Make: pdfCompress},
		{Type: "document", Kind: "pdf", Verb: "rotate", Use: "FILE", Short: "Rotate the pages of a PDF", Batch: 1, Make: pdfRotate},
		{Type: "document", Kind: "pdf", Verb: "show", Use: "FILE [FILE...]", Short: "Show pages, size, details and encryption of PDFs", Batch: 1, Results: true, Make: pdfShow},
		{Type: "document", Kind: "pdf", Verb: "encrypt", Use: "FILE --password-file FILE", Short: "Lock a PDF with a password (AES-256)", Batch: 1, Make: pdfEncrypt},
		{Type: "document", Kind: "pdf", Verb: "decrypt", Use: "FILE --password-file FILE", Short: "Remove the password from a PDF", Batch: 1, Make: pdfDecrypt},
		{Type: "document", Kind: "pdf", Verb: "edit", Use: "FILE", Short: "Add a watermark or page numbers, or put pages on sheets", Batch: 1, Make: pdfEdit},
		{Type: "document", Kind: "pdf", Area: "page", Verb: "list", Use: "FILE", Short: "List the pages of a PDF with their size and rotation", Batch: 1, Make: pdfPageList},
		{Type: "document", Kind: "pdf", Area: "page", Verb: "move", Use: "FILE --pages PAGES --after N", Short: "Move pages of a PDF to another place", Batch: 1, Make: pdfPageMove},
		{Type: "document", Kind: "pdf", Area: "page", Verb: "extract", Use: "FILE --pages PAGES", Short: "Write the chosen pages of a PDF, in the order given", Batch: 1, Make: pdfPageExtract},
		{Type: "document", Kind: "pdf", Area: "page", Verb: "delete", Use: "FILE --pages PAGES", Short: "Write a PDF without the chosen pages", Batch: 1, Make: pdfPageDelete},
		{Type: "document", Kind: "pdf", Area: "image", Verb: "extract", Use: "FILE", Short: "Save the pictures inside a PDF", Batch: 1, Make: pdfImageExtract},
		{Type: "document", Kind: "pdf", Verb: "check", Use: "FILE [FILE...]", Short: "Check that PDFs follow the specification and their signatures hold", Batch: 2, Experimental: true, Results: true, Make: pdfCheck},
		{Type: "document", Kind: "pdf", Verb: "resize", Use: "FILE", Short: "Set the pages of a PDF to one paper size, or scale them", Batch: 2, Experimental: true, Make: pdfResize},
		{Type: "document", Kind: "pdf", Verb: "crop", Use: "FILE --margin MARGIN", Short: "Cut a margin off the pages of a PDF", Batch: 2, Experimental: true, Make: pdfCrop},
		{Type: "document", Kind: "pdf", Verb: "strip", Use: "FILE", Short: "Remove metadata, annotations, scripts and empty pages from a PDF", Batch: 2, Experimental: true, Make: pdfStrip},
		{Type: "document", Kind: "pdf", Area: "image", Verb: "list", Use: "FILE", Short: "List the pictures inside a PDF", Batch: 2, Experimental: true, Make: pdfImageList},
		{Type: "document", Kind: "pdf", Area: "bookmark", Verb: "list", Use: "FILE", Short: "List the bookmarks of a PDF", Batch: 2, Experimental: true, Make: pdfBookmarkList},
		{Type: "document", Kind: "pdf", Area: "bookmark", Verb: "edit", Use: "FILE --from FILE", Short: "Replace or add the bookmarks of a PDF from a JSON file", Batch: 2, Experimental: true, Make: pdfBookmarkEdit},
		{Type: "document", Kind: "pdf", Area: "attachment", Verb: "list", Use: "FILE", Short: "List the files embedded in a PDF", Batch: 2, Experimental: true, Make: pdfAttachmentList},
		{Type: "document", Kind: "pdf", Area: "attachment", Verb: "extract", Use: "FILE", Short: "Save the files embedded in a PDF", Batch: 2, Experimental: true, Make: pdfAttachmentExtract},
		{Type: "document", Kind: "pdf", Area: "form", Verb: "show", Use: "FILE", Short: "List the fields of the form of a PDF", Batch: 2, Experimental: true, Make: pdfFormShow},
		{Type: "document", Kind: "pdf", Area: "form", Verb: "edit", Use: "FILE --from FILE", Short: "Fill the form of a PDF from a JSON file", Batch: 2, Experimental: true, Make: pdfFormEdit},
		{Type: "document", Kind: "pdf", Verb: "convert", Use: "FILE --to FILE", Short: "Convert a PDF to an editable Word or OpenDocument file", Batch: 2, Needs: "libreoffice", Experimental: true, Make: pdfConvert},
		{Type: "document", Kind: "word", Verb: "convert", Use: "FILE --to FILE", Short: "Convert a Word, OpenDocument or RTF document to PDF or another of them", Batch: 2, Needs: "libreoffice", Experimental: true, Make: wordConvert},
		{Type: "document", Kind: "sheet", Verb: "convert", Use: "FILE --to FILE", Short: "Convert an Excel or OpenDocument spreadsheet to PDF or the other", Batch: 2, Needs: "libreoffice", Experimental: true, Make: sheetConvert},
		{Type: "document", Kind: "slide", Verb: "convert", Use: "FILE --to FILE", Short: "Convert a PowerPoint or OpenDocument presentation to PDF or the other", Batch: 2, Needs: "libreoffice", Experimental: true, Make: slideConvert},
		{Type: "document", Kind: "markdown", Verb: "convert", Use: "[FILE]", Short: "Convert Markdown to HTML", Batch: 2, Experimental: true, Make: markdownConvert},
		{Type: "document", Kind: "markdown", Verb: "format", Use: "[FILE]", Short: "Write Markdown again in one style", Batch: 2, Experimental: true, Make: markdownFormat},
		{Type: "document", Kind: "html", Verb: "read", Use: "[FILE]", Short: "List the title, headings, links and images of an HTML file", Batch: 2, Experimental: true, Make: htmlRead},
		{Type: "document", Kind: "html", Verb: "convert", Use: "[FILE]", Short: "Convert HTML to Markdown", Batch: 2, Experimental: true, Make: htmlConvert},
		{Type: "document", Kind: "html", Verb: "format", Use: "[FILE]", Short: "Pretty-print or minify HTML", Batch: 2, Experimental: true, Make: htmlFormat},
		{Type: "document", Kind: "mail", Verb: "read", Use: "FILE", Short: "Read the header, text and attachments of a mail message", Batch: 2, Experimental: true, Make: mailRead},
		{Type: "document", Kind: "mail", Verb: "extract", Use: "FILE", Short: "Save the attachments of a mail message", Batch: 2, Experimental: true, Make: mailExtract},
		{Type: "document", Kind: "ebook", Verb: "read", Use: "FILE", Short: "Read the details, chapters and text of an EPUB book", Batch: 2, Experimental: true, Make: ebookRead},

		{Type: "image", Verb: "compress", Use: "FILE [FILE...]", Short: "Make images smaller", Batch: 1, Results: true, Make: imageCompress},
		{Type: "image", Verb: "resize", Use: "FILE [FILE...]", Short: "Change the size of images", Batch: 1, Results: true, Make: imageResize},
		{Type: "image", Verb: "convert", Use: "FILE [FILE...]", Short: "Save images as jpg, png or gif", Batch: 1, Results: true, Make: imageConvert},
		{Type: "image", Verb: "crop", Use: "FILE [FILE...]", Short: "Cut images down to a rectangle", Batch: 1, Results: true, Make: imageCrop},
		{Type: "image", Verb: "rotate", Use: "FILE [FILE...]", Short: "Turn images 90, 180 or 270 degrees", Batch: 1, Results: true, Make: imageRotate},
		{Type: "image", Verb: "edit", Use: "FILE [FILE...]", Short: "Add a text watermark or make images gray", Batch: 1, Results: true, Make: imageEdit},
		{Type: "image", Verb: "strip", Use: "FILE [FILE...]", Short: "Remove EXIF, GPS and other details from JPG and PNG images", Batch: 1, Results: true, Make: imageStrip},
		{Type: "image", Verb: "merge", Use: "FILE [FILE...]", Short: "Put images into one PDF", Batch: 1, Make: imageMerge},
		{Type: "image", Area: "qr", Verb: "create", Use: "TEXT", Short: "Make a QR code picture for a text or URL", Batch: 1, Make: qrCreate},
		{Type: "image", Verb: "compare", Use: "FILE FILE", Short: "Compare two pictures pixel by pixel", Batch: 2, Experimental: true, Make: imageCompare},
		{Type: "image", Area: "qr", Verb: "read", Use: "FILE", Short: "Read the text of a clean QR code picture", Batch: 2, Experimental: true, Make: qrRead},
		{Type: "image", Area: "barcode", Verb: "create", Use: "TEXT", Short: "Make a Code 128 or EAN-13 barcode picture", Batch: 2, Experimental: true, Make: barcodeCreate},
		{Type: "image", Area: "icon", Verb: "create", Use: "FILE", Short: "Make an ICO icon file from a picture", Batch: 2, Experimental: true, Make: iconCreate},
		{Type: "image", Area: "chart", Verb: "create", Use: "[FILE]", Short: "Draw a bar, line or pie chart from CSV as SVG or PNG", Batch: 2, Experimental: true, Make: chartCreate},
		{Type: "image", Area: "color", Verb: "convert", Use: "COLOR", Short: "Write a colour as hex, RGB, HSL and CMYK", Batch: 2, Experimental: true, Make: colorConvert},
		{Type: "image", Area: "color", Verb: "extract", Use: "FILE", Short: "List the main colours of a picture", Batch: 2, Experimental: true, Make: colorExtract},

		{Type: "network", Kind: "tls", Verb: "check", Use: "HOST", Short: "Check the TLS certificate of a host", Batch: 1, Make: tlsCheck},
		{Type: "network", Kind: "http", Verb: "show", Use: "URL", Short: "Show the status, redirects and headers of a URL", Batch: 1, Make: httpShow},
		{Type: "network", Kind: "domain", Verb: "list", Use: "DOMAIN", Short: "List the certificates logged for a domain", Batch: 1, Make: domainList},
		{Type: "network", Kind: "dns", Verb: "show", Use: "DOMAIN", Short: "Show the DNS records of a domain", Batch: 1, Make: dnsShow},
		{Type: "network", Kind: "email", Verb: "check", Use: "DOMAIN", Short: "Check the MX, SPF and DMARC setup of a domain", Batch: 1, Make: emailCheck},
		{Type: "network", Kind: "dns", Verb: "check", Use: "DOMAIN", Short: "Check the name servers, zone transfer and DNSSEC of a domain", Batch: 2, Experimental: true, Make: dnsCheck},
		{Type: "network", Kind: "domain", Verb: "check", Use: "DOMAIN", Short: "Say whether a domain name is still free, from DNS", Batch: 2, Experimental: true, Make: domainCheck},
		{Type: "network", Kind: "ip", Verb: "list", Use: "[RANGE]", Short: "List the devices on a local network", Batch: 2, Experimental: true, Make: ipList},
		{Type: "network", Kind: "port", Verb: "list", Use: "HOST", Short: "List the open TCP ports of one host", Batch: 2, Experimental: true, Make: portList},
		{Type: "network", Kind: "route", Verb: "show", Use: "HOST", Short: "Show the route to a host, hop by hop", Batch: 2, Experimental: true, Make: routeShow},
		{Type: "network", Kind: "email", Verb: "read", Use: "FILE", Short: "Read the header of a message or a DMARC report", Batch: 2, Experimental: true, Make: emailRead},
		{Type: "web", Kind: "page", Verb: "read", Use: "URL", Short: "Read a web page as Markdown", Batch: 2, Experimental: true, Make: webPageRead},
		{Type: "web", Kind: "page", Verb: "extract", Use: "URL", Short: "List the links, images, headings and meta data of a web page", Batch: 2, Experimental: true, Make: webPageExtract},
		{Type: "web", Kind: "page", Verb: "check", Use: "URL", Short: "Check the title, headings, images and headers of a web page", Batch: 2, Experimental: true, Make: webPageCheck},
		{Type: "web", Kind: "site", Verb: "list", Use: "URL", Short: "List the pages of a site from its sitemap or links", Batch: 2, Experimental: true, Make: webSiteList},
		{Type: "network", Kind: "email", Verb: "test", Use: "HOST", Short: "Test a mail server: greeting, STARTTLS, certificate, relay", Batch: 2, Experimental: true, Make: emailTest},

		{Type: "security", Kind: "jwt", Verb: "show", Use: "[FILE]", Short: "Show the header and claims of a JWT", Batch: 1, Make: jwtShow},
		{Type: "security", Kind: "secret", Verb: "create", Short: "Make random secrets for API keys and tokens", Batch: 1, Make: secretCreate},
		{Type: "security", Kind: "password", Verb: "check", Short: "Score how strong a password is, or check it against a hash", Batch: 2, Experimental: true, Make: securityPasswordCheck},
		{Type: "security", Kind: "password", Verb: "hash", Short: "Hash a password with Argon2id or bcrypt", Batch: 2, Experimental: true, Make: securityPasswordHash},
		{Type: "security", Kind: "certificate", Verb: "show", Use: "[FILE]", Short: "Show the certificates of a PEM, DER or PKCS#12 file", Batch: 2, Experimental: true, Make: securityCertificateShow},
		{Type: "security", Kind: "certificate", Verb: "check", Use: "[FILE]", Short: "Check the dates, chain, host and key of a certificate file", Batch: 2, Experimental: true, Make: securityCertificateCheck},
		{Type: "security", Kind: "certificate", Verb: "convert", Use: "[FILE]", Short: "Convert a certificate between PEM, DER and PKCS#12", Batch: 2, Experimental: true, Make: securityCertificateConvert},
		{Type: "security", Kind: "uuid", Verb: "create", Short: "Make random UUIDs (version 4 or 7)", Batch: 1, Make: uuidCreate},

		{Type: "text", Verb: "encode", Use: "[TEXT]", Short: "Encode text or a file as base64, base32, hex, URL or HTML", Batch: 1, Make: textEncode},
		{Type: "text", Verb: "decode", Use: "[TEXT]", Short: "Decode base64, base32, hex, URL or HTML text", Batch: 1, Make: textDecode},
		{Type: "text", Verb: "hash", Use: "[TEXT]", Short: "Print the checksum or HMAC of a text", Batch: 1, Make: textHash},
		{Type: "text", Verb: "edit", Use: "[TEXT]", Short: "Replace, tidy, sort or deduplicate the lines of a text", Batch: 2, Experimental: true, Make: textEdit},
		{Type: "text", Verb: "query", Use: "PATTERN [TEXT]", Short: "Find what a regular expression matches in a text", Batch: 2, Experimental: true, Make: textQuery},
		{Type: "text", Verb: "split", Use: "[TEXT]", Short: "Cut a long text into parts by lines, size or headings", Batch: 2, Experimental: true, Make: textSplit},
		{Type: "text", Verb: "create", Use: "KIND", Short: "Make lorem ipsum text or ULIDs", Batch: 2, Experimental: true, Make: textCreate},

		{Type: "video", Verb: "convert", Use: "FILE --to FILE", Short: "Convert a video to MP4, MKV, WebM, MOV, AVI or GIF", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: videoConvert},
		{Type: "audio", Verb: "convert", Use: "FILE --to FILE", Short: "Convert audio, or the sound of a video, to MP3, M4A, WAV, FLAC or Ogg", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: audioConvert},
		{Type: "video", Verb: "compress", Use: "FILE --to FILE", Short: "Make a video smaller as H.264 in MP4, MKV or MOV", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: videoCompress},
		{Type: "video", Verb: "trim", Use: "FILE --to FILE", Short: "Keep the part of a video between two times", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: videoTrim},
		{Type: "video", Verb: "extract", Use: "FILE --to FILE", Short: "Take the sound or one frame out of a video", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: videoExtract},
		{Type: "video", Verb: "show", Use: "FILE", Short: "Show the format, length and streams of a video or audio file", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: videoShow},
		{Type: "audio", Verb: "compress", Use: "FILE --to FILE", Short: "Make audio smaller at a lower bitrate", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: audioCompress},
		{Type: "audio", Verb: "trim", Use: "FILE --to FILE", Short: "Keep the part of an audio file between two times", Batch: 1, Needs: "ffmpeg", Experimental: true, Make: audioTrim},
		{Type: "video", Area: "subtitle", Verb: "convert", Use: "[FILE]", Short: "Convert subtitles between SRT and WebVTT", Batch: 2, Experimental: true, Make: videoSubtitleConvert},
		{Type: "video", Area: "subtitle", Verb: "edit", Use: "[FILE]", Short: "Shift or stretch the times of subtitles", Batch: 2, Experimental: true, Make: videoSubtitleEdit},

		{Type: "time", Verb: "show", Use: "[TIME]", Short: "Show a time in several zones, with its Unix time", Batch: 2, Experimental: true, Make: timeShow},
		{Type: "time", Verb: "convert", Use: "TIME", Short: "Write a time in another zone or form", Batch: 2, Experimental: true, Make: timeConvert},
		{Type: "time", Verb: "compare", Use: "TIME TIME", Short: "Show the difference between two times", Batch: 2, Experimental: true, Make: timeCompare},
		{Type: "time", Area: "cron", Verb: "show", Use: "SCHEDULE", Short: "Say when a cron schedule runs, and list its next runs", Batch: 2, Experimental: true, Make: timeCronShow},

		{Type: "number", Verb: "convert", Use: "NUMBER", Short: "Write a number in other bases and as a Roman numeral", Batch: 2, Experimental: true, Make: numberConvert},
		{Type: "number", Area: "unit", Verb: "convert", Use: "QUANTITY [UNIT]", Short: "Convert a quantity to other units", Batch: 2, Experimental: true, Make: numberUnitConvert},

		{Type: "data", Kind: "json", Verb: "format", Use: "[FILE]", Short: "Pretty-print or minify JSON, and sort its keys", Batch: 1, Make: dataJSONFormat},
		{Type: "data", Kind: "json", Verb: "check", Use: "[FILE]", Short: "Check that a file is valid JSON", Batch: 1, Make: dataJSONCheck},
		{Type: "data", Kind: "json", Verb: "convert", Use: "[FILE]", Short: "Convert JSON to YAML or CSV", Batch: 1, Make: dataJSONConvert},
		{Type: "data", Kind: "json", Verb: "show", Use: "[FILE]", Short: "Show the shape of JSON: top, depth, keys and value counts", Batch: 2, Experimental: true, Make: dataJSONShow},
		{Type: "data", Kind: "json", Verb: "query", Use: "QUERY [FILE]", Short: "Select values from JSON with JSONPath", Batch: 2, Experimental: true, Make: dataJSONQuery},
		{Type: "data", Kind: "json", Verb: "compare", Use: "FILE FILE", Short: "List the differences between two JSON files", Batch: 2, Experimental: true, Make: dataJSONCompare},
		{Type: "data", Kind: "json", Verb: "create", Use: "[SCHEMA]", Short: "Make sample JSON that fits a JSON Schema", Batch: 2, Experimental: true, Make: dataJSONCreate},
		{Type: "data", Kind: "yaml", Verb: "format", Use: "[FILE]", Short: "Write YAML again with even indentation", Batch: 2, Experimental: true, Make: dataYAMLFormat},
		{Type: "data", Kind: "yaml", Verb: "check", Use: "[FILE]", Short: "Check that a file is valid YAML", Batch: 2, Experimental: true, Make: dataYAMLCheck},
		{Type: "data", Kind: "yaml", Verb: "convert", Use: "[FILE]", Short: "Convert YAML to JSON or CSV", Batch: 1, Make: dataYAMLConvert},
		{Type: "data", Kind: "yaml", Verb: "compare", Use: "FILE FILE", Short: "List the differences between two YAML files", Batch: 2, Experimental: true, Make: dataYAMLCompare},
		{Type: "data", Kind: "xml", Verb: "format", Use: "[FILE]", Short: "Indent or minify XML", Batch: 2, Experimental: true, Make: dataXMLFormat},
		{Type: "data", Kind: "xml", Verb: "check", Use: "[FILE]", Short: "Check that a file is well-formed XML", Batch: 2, Experimental: true, Make: dataXMLCheck},
		{Type: "data", Kind: "xml", Verb: "convert", Use: "[FILE]", Short: "Convert XML to JSON or YAML", Batch: 2, Experimental: true, Make: dataXMLConvert},
		{Type: "data", Kind: "xml", Verb: "query", Use: "XPATH [FILE]", Short: "Select from XML with XPath", Batch: 2, Experimental: true, Make: dataXMLQuery},
		{Type: "data", Kind: "toml", Verb: "format", Use: "[FILE]", Short: "Write TOML again in one layout", Batch: 2, Experimental: true, Make: dataTOMLFormat},
		{Type: "data", Kind: "toml", Verb: "check", Use: "[FILE]", Short: "Check that a file is valid TOML", Batch: 2, Experimental: true, Make: dataTOMLCheck},
		{Type: "data", Kind: "toml", Verb: "convert", Use: "[FILE]", Short: "Convert TOML to JSON or YAML", Batch: 2, Experimental: true, Make: dataTOMLConvert},
		{Type: "data", Kind: "csv", Verb: "convert", Use: "[FILE]", Short: "Convert CSV to JSON or YAML", Batch: 1, Make: dataCSVConvert},
		{Type: "data", Kind: "csv", Verb: "format", Use: "[FILE]", Short: "Write CSV again with even quoting, separator and line ends", Batch: 2, Experimental: true, Make: dataCSVFormat},
		{Type: "data", Kind: "csv", Verb: "check", Use: "[FILE]", Short: "Check that a file is valid CSV, listing every bad row", Batch: 2, Experimental: true, Make: dataCSVCheck},
		{Type: "data", Kind: "csv", Verb: "edit", Use: "[FILE]", Short: "Keep, drop, reorder or rename CSV columns", Batch: 2, Experimental: true, Make: dataCSVEdit},
		{Type: "data", Kind: "csv", Verb: "split", Use: "[FILE]", Short: "Split CSV into files of N rows, each with the header", Batch: 2, Experimental: true, Make: dataCSVSplit},
		{Type: "data", Kind: "csv", Verb: "compare", Use: "FILE FILE", Short: "List the differences between two CSV files", Batch: 2, Experimental: true, Make: dataCSVCompare},
		{Type: "data", Kind: "csv", Verb: "create", Use: "[SCHEMA]", Short: "Make sample CSV rows from a JSON Schema", Batch: 2, Experimental: true, Make: dataCSVCreate},

		{Type: "archive", Verb: "create", Use: "FILE|FOLDER [...] --to ARCHIVE", Short: "Pack files and folders into a zip, tar or tar.gz", Batch: 1, Experimental: true, Make: archiveCreate},
		{Type: "archive", Verb: "convert", Use: "ARCHIVE --to ARCHIVE", Short: "Write an archive again as zip, tar or tar.gz", Batch: 2, Experimental: true, Make: archiveConvert},
		{Type: "archive", Verb: "extract", Use: "ARCHIVE", Short: "Unpack an archive into a folder, never outside it", Batch: 1, Experimental: true, Make: archiveExtract},
		{Type: "archive", Verb: "list", Use: "ARCHIVE", Short: "List the entries of an archive", Batch: 1, Experimental: true, Make: archiveList},
		{Type: "archive", Verb: "check", Use: "ARCHIVE", Short: "Read an archive whole and flag entries that leave its folder", Batch: 2, Experimental: true, Make: archiveCheck},

		{Type: "file", Verb: "hash", Use: "FILE [FILE...]", Short: "Print the checksum of files", Batch: 1, Results: true, Make: fileHash},
		{Type: "file", Verb: "check", Use: "[FILE...] --sum-file FILE", Short: "Compare files with a list of checksums", Batch: 1, Make: fileCheck},

		{Type: "agent", Kind: "skill", Verb: "install", Short: "Teach Claude Code, Codex, Cursor and Gemini CLI to use Toolips", Batch: 1, Make: skillInstall},

		{Type: "engine", Verb: "install", Use: "NAME", Short: "Download and check an engine such as ffmpeg, after asking once", Batch: 1, Experimental: true, Make: engineInstall},
		{Type: "engine", Verb: "list", Short: "List the engines Toolips can install and where each is found", Batch: 1, Experimental: true, Make: engineList},
		{Type: "engine", Verb: "test", Use: "NAME", Short: "Run the engine that commands use and print its version", Batch: 1, Experimental: true, Make: engineTest},
		{Type: "engine", Verb: "uninstall", Use: "NAME", Short: "Remove an engine that Toolips installed", Batch: 1, Experimental: true, Make: engineUninstall},

		{Type: "snippet", Verb: "create", Use: "NAME --step STEP [--step STEP...]", Short: "Save a chain of Toolips commands under a name", Batch: 2, Experimental: true, Make: snippetCreate},
		{Type: "snippet", Verb: "edit", Use: "NAME", Short: "Change the steps or description of a saved snippet", Batch: 2, Experimental: true, Make: snippetEdit},
		{Type: "snippet", Verb: "exec", Use: "NAME [INPUT...]", Short: "Run a saved snippet on files, or on each new file of a folder", Batch: 2, Experimental: true, Make: snippetExec},
		{Type: "snippet", Verb: "list", Short: "List the saved snippets", Batch: 2, Experimental: true, Make: snippetList},
		{Type: "snippet", Verb: "show", Use: "NAME", Short: "Show the steps, tier and file of a saved snippet", Batch: 2, Experimental: true, Make: snippetShow},
		{Type: "snippet", Verb: "rename", Use: "NAME NEW-NAME", Short: "Give a saved snippet a new name", Batch: 2, Experimental: true, Make: snippetRename},
		{Type: "snippet", Verb: "remove", Use: "NAME", Short: "Remove a saved snippet", Batch: 2, Experimental: true, Make: snippetRemove},

		{Type: "config", Verb: "get", Use: "KEY", Short: "Print one setting", Batch: 2, Experimental: true, Make: configGet},
		{Type: "config", Verb: "set", Use: "KEY VALUE", Short: "Set one setting", Batch: 2, Experimental: true, Make: configSet},
		{Type: "config", Verb: "show", Short: "Show every setting and the file they are kept in", Batch: 2, Experimental: true, Make: configShow},

		{Verb: "status", Short: "List the long runs of engine commands and their state", Batch: 1, Experimental: true, Make: cmdStatus},
		{Verb: "list", Short: "List the commands", Batch: 1, Make: cmdList},
		{Verb: "version", Short: "Print the toolips version", Batch: 1, Make: cmdVersion},
		{Verb: "schema", Use: "[TYPE [KIND [VERB]]]", Short: "Print every command with its flags and tier, as JSON", Batch: 1, Make: cmdSchema},
	}
}

// node describes a level above the verbs: a type, a kind or an area.
type node struct {
	short   string
	example string
	group   string // top level only: which group of the root help
}

var nodes = map[string]node{
	"document":                {"Work with PDFs and other documents", "toolips document pdf merge a.pdf b.pdf --to all.pdf", "types"},
	"document pdf":            {"PDF files", "toolips document pdf merge a.pdf b.pdf --to all.pdf", ""},
	"document pdf page":       {"Pages of a PDF", "toolips document pdf page delete a.pdf --pages 2-3 --to b.pdf", ""},
	"document pdf image":      {"Pictures inside a PDF", "toolips document pdf image extract a.pdf --to-dir pictures", ""},
	"document pdf bookmark":   {"Bookmarks of a PDF", "toolips document pdf bookmark list a.pdf", ""},
	"document pdf attachment": {"Files embedded in a PDF", "toolips document pdf attachment extract a.pdf --to-dir files", ""},
	"document pdf form":       {"The form of a PDF", "toolips document pdf form edit a.pdf --from values.json --to filled.pdf", ""},
	"document word":           {"Word, OpenDocument and RTF documents", "toolips document word convert report.docx --to report.pdf", ""},
	"document sheet":          {"Excel and OpenDocument spreadsheets", "toolips document sheet convert book.xlsx --to book.pdf", ""},
	"document slide":          {"PowerPoint and OpenDocument presentations", "toolips document slide convert deck.pptx --to deck.pdf", ""},
	"document markdown":       {"Markdown files", "toolips document markdown convert README.md --to README.html", ""},
	"document html":           {"HTML files", "toolips document html convert page.html --to page.md", ""},
	"document mail":           {"Mail messages (.eml)", "toolips document mail read message.eml", ""},
	"document ebook":          {"EPUB books", "toolips document ebook read book.epub", ""},
	"image":                   {"Work with pictures", "toolips image compress photo.jpg", "types"},
	"image qr":                {"QR codes", "toolips image qr create https://example.com --to qr.png", ""},
	"image barcode":           {"Barcodes", "toolips image barcode create TL-0042 --to label.png", ""},
	"image icon":              {"Icon files", "toolips image icon create logo.png --to favicon.ico", ""},
	"image chart":             {"Charts", "toolips image chart create sales.csv --to sales.svg", ""},
	"image color":             {"Colours", "toolips image color convert \"#ff8800\"", ""},
	"archive":                 {"Pack, list, check, convert and unpack zip, tar and tar.gz archives", "toolips archive extract site.tar.gz --to-dir site", "types"},
	"file":                    {"Work with files and folders", "toolips file hash release.tar.gz", "types"},
	"security":                {"Read tokens and certificates, check and hash passwords, make secrets and UUIDs", "toolips security jwt show token.txt", "types"},
	"security password":       {"Passwords", "toolips security password check --password-file pw.txt", ""},
	"security certificate":    {"X.509 certificates in PEM, DER and PKCS#12 files", "toolips security certificate show server.pem", ""},
	"security jwt":            {"JSON Web Tokens", "toolips security jwt show token.txt", ""},
	"security secret":         {"Random secrets", "toolips security secret create --bytes 32", ""},
	"security uuid":           {"UUIDs", "toolips security uuid create --version 7", ""},
	"data":                    {"Format, check, query, compare and convert JSON, YAML, XML, TOML and CSV", "toolips data json format a.json", "types"},
	"data json":               {"JSON files", "toolips data json format a.json --minify", ""},
	"data yaml":               {"YAML files", "toolips data yaml convert a.yaml --format json", ""},
	"data xml":                {"XML files", "toolips data xml format feed.xml", ""},
	"data toml":               {"TOML files", "toolips data toml convert pyproject.toml --format json", ""},
	"data csv":                {"CSV files", "toolips data csv convert a.csv --format json", ""},
	"text":                    {"Edit, query, split, encode, decode and hash text", "toolips text encode \"hello world\"", "types"},
	"video":                   {"Work with video files", "toolips video subtitle convert movie.srt --to movie.vtt", "types"},
	"audio":                   {"Work with sound files", "toolips audio convert talk.wav --to talk.mp3", "types"},
	"engine":                  {"Install the outside programs some commands run, such as ffmpeg", "toolips engine install ffmpeg", "own"},
	"video subtitle":          {"Subtitle files (SRT and WebVTT)", "toolips video subtitle edit movie.srt --shift 2s --to fixed.srt", ""},
	"time":                    {"Show, convert and compare times and time zones, and read cron schedules", "toolips time show --zone Asia/Jakarta", "types"},
	"time cron":               {"Cron schedules", "toolips time cron show \"0 9 * * mon-fri\"", ""},
	"number":                  {"Convert numbers between bases and units", "toolips number convert 0xff", "types"},
	"number unit":             {"Units of measure", "toolips number unit convert \"5 km\" mi", ""},
	"network":                 {"Look up hosts, domains and mail setup (connects over the network)", "toolips network tls check example.com", "types"},
	"network tls":             {"TLS certificates", "toolips network tls check example.com", ""},
	"network http":            {"Web servers", "toolips network http show https://example.com", ""},
	"network domain":          {"Domain names", "toolips network domain list example.com", ""},
	"network dns":             {"DNS records", "toolips network dns show example.com", ""},
	"network email":           {"Mail setup of a domain", "toolips network email check example.com", ""},
	"network ip":              {"Devices on a local network", "toolips network ip list 192.168.1.0/24", ""},
	"network port":            {"Open ports of a host", "toolips network port list localhost", ""},
	"network route":           {"The route to a host", "toolips network route show example.com", ""},
	"web":                     {"Read and check web pages and sites (connects over the network)", "toolips web page read https://example.com", "types"},
	"web page":                {"One web page", "toolips web page read https://example.com", ""},
	"web site":                {"The pages of one site", "toolips web site list https://example.com", ""},
	"snippet":                 {"Save chains of Toolips commands and run them", "toolips snippet exec shrink photo.jpg", "own"},
	"config":                  {"Read and change the settings of Toolips", "toolips config set pretty true", "builtins"},
	"agent":                   {"Set up AI agents to use toolips", "toolips agent skill install --project", "about"},
	"agent skill":             {"The toolips skill for AI agents", "toolips agent skill install --project", ""},
}

// topGroups are the groups of the root help, in order (spec 2.2). A group
// with no command in this release is not shown.
var topGroups = []struct{ id, title string }{
	{"builtins", "Built-ins:"},
	{"types", "Types:"},
	{"own", "Toolips' own:"},
	{"across", "Across types:"},
	{"about", "About Toolips:"},
}

// typeWords is the closed list of the JSON field of the input: the word of
// the type, as in `{"document": ["a.pdf"]}`.
var typeWords = []string{
	"document", "image", "video", "audio", "archive", "file", "data", "text",
	"security", "network", "web", "time", "number",
	"snippet", "engine", "model",
}

// verbClass is the closed vocabulary (spec 3.1): every verb and the class
// help groups it under. The build fails on a verb outside it.
var verbClass = map[string]string{
	"show": "look", "list": "look", "read": "look", "hash": "look",
	"check": "check", "test": "check", "compare": "check",
	"query": "run", "exec": "run",
	"convert": "change", "compress": "change", "resize": "change", "crop": "change", "rotate": "change", "trim": "change",
	"merge": "change", "split": "change", "extract": "change", "edit": "change", "move": "change", "delete": "change",
	"strip": "change", "redact": "change", "format": "change", "encode": "change", "decode": "change",
	"encrypt": "protect", "decrypt": "protect", "sign": "protect",
	"create": "make",
	"rename": "own", "remove": "own",
	"install": "setup", "uninstall": "setup",
	"start": "life", "stop": "life", "status": "life",
	"get": "settings", "set": "settings",
	"update": "about", "version": "about", "schema": "about", "doctor": "about",
}

// classOrder is the order of the verb groups in help.
var classOrder = []struct{ id, title string }{
	{"kinds", "Kinds:"}, {"parts", "Parts:"},
	{"look", "Look:"}, {"check", "Check:"}, {"run", "Run:"}, {"change", "Change:"},
	{"protect", "Protect:"}, {"make", "Make:"}, {"own", "Own list:"},
	{"setup", "Setup:"}, {"life", "Running:"}, {"settings", "Settings:"}, {"about", "About:"},
}

type tier string

const (
	tierRead    tier = "read"    // looks only
	tierChange  tier = "change"  // writes a new file
	tierConfirm tier = "confirm" // an agent needs --yes
	tierSafety  tier = "safety"  // an agent needs --yes, for a safety setting
	tierPerson  tier = "person"  // only a person
)

// tiers is keyed by "TYPE VERB", and by the whole path only where one path
// differs from its type and verb. A built-in is keyed by its verb. A test
// fails when a command has no tier, or a row names no command.
var tiers = map[string]tier{
	"document show": tierRead, "document list": tierRead,
	"document move":  tierChange,
	"document merge": tierChange, "document split": tierChange, "document compress": tierChange,
	"document rotate": tierChange, "document edit": tierChange, "document encrypt": tierChange,
	"document decrypt": tierChange, "document extract": tierChange, "document delete": tierChange,
	"document check": tierRead, "document resize": tierChange, "document crop": tierChange,
	"document strip": tierChange, "document read": tierRead, "document convert": tierChange,
	"document format": tierChange,

	"image compress": tierChange, "image resize": tierChange, "image convert": tierChange,
	"image crop": tierChange, "image rotate": tierChange, "image edit": tierChange,
	"image strip": tierChange, "image merge": tierChange, "image create": tierChange,
	"image compare": tierRead, "image read": tierRead, "image extract": tierRead,
	"image color convert": tierRead,

	"network check": tierRead, "network show": tierRead, "network list": tierRead,
	"network read": tierRead, "network test": tierRead,
	"network ip list": tierConfirm, "network port list": tierConfirm,
	"web read": tierRead, "web extract": tierRead, "web check": tierRead, "web list": tierRead,
	"security show": tierRead, "security create": tierRead,
	"security check": tierRead, "security hash": tierRead, "security convert": tierChange,
	"text encode": tierChange, "text decode": tierChange, "text hash": tierRead,
	"text edit": tierChange, "text query": tierRead, "text split": tierChange, "text create": tierRead,
	"video convert": tierChange, "video edit": tierChange, "video compress": tierChange,
	"video trim": tierChange, "video extract": tierChange, "video show": tierRead,
	"audio convert": tierChange, "audio compress": tierChange, "audio trim": tierChange,

	// A download: a person is asked once, and an agent needs --yes.
	"engine install": tierConfirm, "engine list": tierRead, "engine test": tierRead, "engine uninstall": tierChange,
	"time show": tierRead, "time convert": tierRead, "time compare": tierRead,
	"number convert": tierRead,
	"file hash":      tierRead, "file check": tierRead,
	"archive create": tierChange, "archive convert": tierChange, "archive extract": tierChange, "archive list": tierRead, "archive check": tierRead,
	"data format": tierChange, "data check": tierRead, "data convert": tierChange,
	"data show": tierRead, "data query": tierRead, "data compare": tierRead, "data create": tierChange,
	"data edit": tierChange, "data split": tierChange,

	// The home-wide install is for a person; --project lowers it to change.
	"agent install": tierPerson,

	// A snippet run takes the highest tier of its steps, and needs --yes from
	// an agent when a step writes or uses the network (snippetPlan).
	"snippet create": tierChange, "snippet edit": tierChange, "snippet exec": tierConfirm,
	"snippet list": tierRead, "snippet show": tierRead, "snippet rename": tierChange, "snippet remove": tierChange,
	"config get": tierRead, "config set": tierChange, "config show": tierRead,

	"list": tierRead, "status": tierRead, "version": tierRead, "schema": tierRead,
}

// tierOf is the tier of a command, and whether the table has one.
func tierOf(c capability) (tier, bool) {
	for _, key := range tierKeys(c) {
		if t, ok := tiers[key]; ok {
			return t, true
		}
	}
	return "", false
}

func tierKeys(c capability) []string {
	keys := []string{c.path()}
	if c.Type != "" {
		keys = append(keys, c.Type+" "+c.Verb)
	}
	return keys
}

// buildTree attaches every row of the table to root as a cobra command, with
// the levels above it, their help groups and their examples.
func buildTree(root *cobra.Command) {
	made := map[string]*cobra.Command{}
	used := map[string]bool{}
	for i := range caps {
		c := caps[i]
		words := c.words()
		parent := root
		for j := 0; j < len(words)-1; j++ {
			key := strings.Join(words[:j+1], " ")
			n := made[key]
			if n == nil {
				meta := nodes[key]
				n = &cobra.Command{Use: words[j], Short: meta.short, Example: "  " + meta.example}
				level := "parts"
				if words[j] == c.Kind && j == 1 {
					level = "kinds"
				}
				n.Annotations = map[string]string{"level": level}
				if j == 0 {
					n.GroupID = meta.group
					used[meta.group] = true
				}
				parent.AddCommand(n)
				made[key] = n
			}
			parent = n
		}
		leaf := c.Make()
		if c.Needs != "" {
			addSession(leaf)
		}
		leaf.Use = strings.TrimSpace(words[len(words)-1] + " " + c.Use)
		leaf.Short = c.Short
		if leaf.Annotations == nil {
			leaf.Annotations = map[string]string{}
		}
		leaf.Annotations["path"] = c.path()
		if c.Results {
			long := leaf.Long
			if long == "" {
				long = c.Short + "."
			}
			leaf.Long = long + "\n\n" + resultsHelp
		}
		if c.Experimental {
			long := leaf.Long
			if long == "" {
				long = c.Short + "."
			}
			leaf.Long = long + "\n\n" + experimentalHelp
		}
		if c.Type != "" && isTypeWord(c.Type) && leaf.Annotations["inputs"] != "text" {
			leaf.Annotations["field"] = c.Type
		}
		if parent == root {
			leaf.GroupID = "builtins"
			used["builtins"] = true
		} else {
			leaf.Annotations["level"] = "verb"
			leaf.GroupID = verbClass[c.Verb]
		}
		parent.AddCommand(leaf)
	}
	for _, tg := range topGroups {
		if used[tg.id] {
			root.AddGroup(&cobra.Group{ID: tg.id, Title: tg.title})
		}
	}
	root.SetCompletionCommandGroupID("builtins")
	for _, n := range made {
		addChildGroups(n)
	}
}

func isTypeWord(s string) bool {
	for _, w := range typeWords {
		if w == s {
			return true
		}
	}
	return false
}

// addChildGroups gives a level the help groups its children need: kinds,
// parts and one group per class of verb, in a fixed order.
func addChildGroups(n *cobra.Command) {
	need := map[string]bool{}
	for _, ch := range n.Commands() {
		if ch.Annotations["level"] == "verb" {
			ch.GroupID = verbClass[ch.Name()]
		} else {
			ch.GroupID = ch.Annotations["level"]
		}
		need[ch.GroupID] = true
	}
	for _, g := range classOrder {
		if need[g.id] {
			n.AddGroup(&cobra.Group{ID: g.id, Title: g.title})
		}
	}
}

// leafCaps are the rows of the table in path order, for schema and tests.
func sortedCaps() []capability {
	out := append([]capability(nil), caps...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].path() < out[j].path() })
	return out
}
