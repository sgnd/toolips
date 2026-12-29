package out

import "fmt"

// Exit codes are part of the public contract. Agents may branch on them, and
// they are the same in every Efolusi command line.
const (
	ExitOK          = 0
	ExitFailed      = 1 // a local failure
	ExitInvalid     = 2 // invalid input, unsupported, usage
	ExitNotFound    = 3 // not found, or a tool is missing
	ExitUnreachable = 4 // unreachable, TLS, authentication
	ExitDenied      = 5 // denied or failed on the far side
	ExitRequired    = 6 // an approval is required, or a person said no
	ExitTimeout     = 7 // timeout, still running
	ExitExists      = 8 // exists, conflict
)

// Code is one error code of the catalogue. A code is SUBJECT_OUTCOME, and one
// code has one meaning and one exit code. Code values exist only here, so
// no command can print a code that is not in the catalogue. A reserved code
// is kept for a command to come: no command answers with it yet, and the
// README leaves it out.
type Code struct {
	Name     string
	Exit     int
	Reserved bool
}

var catalogue []Code

func def(name string, exit int) Code {
	c := Code{Name: name, Exit: exit}
	catalogue = append(catalogue, c)
	return c
}

func reserved(name string, exit int) Code {
	c := Code{Name: name, Exit: exit, Reserved: true}
	catalogue = append(catalogue, c)
	return c
}

// Catalogue is every error code, in the order they are defined.
func Catalogue() []Code { return append([]Code(nil), catalogue...) }

var (
	CodeUsage            = def("USAGE", ExitInvalid)
	CodePDFInvalid       = def("PDF_INVALID", ExitInvalid)
	CodePDFTooLarge      = def("PDF_TOO_LARGE", ExitInvalid)
	CodeImageInvalid     = def("IMAGE_INVALID", ExitInvalid)
	CodeFormatNotSupp    = def("FORMAT_UNSUPPORTED", ExitInvalid)
	CodeQRTooLong        = def("QR_TOO_LONG", ExitInvalid)
	CodeJWTInvalid       = def("JWT_INVALID", ExitInvalid)
	CodeSumFileInvalid   = def("SUM_FILE_INVALID", ExitInvalid)
	CodeEncodingBad      = def("ENCODING_INVALID", ExitInvalid)         // text that is not valid in the encoding `text decode` was given
	CodeInputTooLarge    = def("INPUT_TOO_LARGE", ExitInvalid)          // a text or data input, key or password over its limit
	CodeJSONInvalid      = def("JSON_INVALID", ExitInvalid)             // input that is not one valid JSON value
	CodeYAMLInvalid      = def("YAML_INVALID", ExitInvalid)             // input that is not valid YAML
	CodeCSVInvalid       = def("CSV_INVALID", ExitInvalid)              // input that is not valid CSV, or a header that names a column twice
	CodeXMLInvalid       = def("XML_INVALID", ExitInvalid)              // input that is not one well-formed XML document
	CodeTOMLInvalid      = def("TOML_INVALID", ExitInvalid)             // input that is not valid TOML
	CodeDataComplex      = def("DATA_TOO_COMPLEX", ExitInvalid)         // data nested too deep, or YAML aliases that expand too far
	CodeDataUnsupp       = def("DATA_UNSUPPORTED", ExitInvalid)         // data the target format cannot hold, or input a reader does not take
	CodeSubtitleInvalid  = def("SUBTITLE_INVALID", ExitInvalid)         // input that is not a valid SubRip or WebVTT file
	CodeCertInvalid      = def("CERTIFICATE_INVALID", ExitInvalid)      // input that holds no certificate or key that can be read
	CodeCertCheckFailed  = def("CERTIFICATE_CHECK_FAILED", ExitInvalid) // a check of `security certificate check` that failed: dates, chain or host
	CodeCertKeyMismatch  = def("CERTIFICATE_KEY_MISMATCH", ExitInvalid) // a private key that does not belong to its certificate
	CodePasswordHashBad  = def("PASSWORD_HASH_INVALID", ExitInvalid)    // a hash that is not a bcrypt or Argon2id hash that can be read
	CodePDFSignatureBad  = def("PDF_SIGNATURE_INVALID", ExitInvalid)    // a digital signature of a PDF that does not match its bytes or certificate
	CodeArchiveInvalid   = def("ARCHIVE_INVALID", ExitInvalid)          // a zip, tar or tar.gz that is damaged, cut short, or no archive
	CodeArchiveUnsafe    = def("ARCHIVE_UNSAFE", ExitInvalid)           // an archive entry whose name or link leaves the archive's folder
	CodeEncryptedInvalid = def("ENCRYPTED_FILE_INVALID", ExitInvalid)   // an age file that is damaged, changed or not an age file

	CodeInputNotFound  = def("INPUT_NOT_FOUND", ExitNotFound)
	CodeDomainNotFound = def("DOMAIN_NOT_FOUND", ExitNotFound)
	CodeEngineMissing  = def("ENGINE_MISSING", ExitNotFound)     // a target only an engine writes, such as a PDF from Markdown
	CodeModelMissing   = reserved("MODEL_MISSING", ExitNotFound) // the first model arrives in batch 3

	CodePDFPassword = def("PDF_PASSWORD_WRONG", ExitUnreachable) // a PDF that needs a password and is not opened, by the password given or because the command takes none

	CodePasswordWrong   = def("PASSWORD_WRONG", ExitUnreachable) // a password that does not match its hash, or does not open a PFX file
	CodeHostUnreachable = def("HOST_UNREACHABLE", ExitUnreachable)
	CodeTLSFailed       = def("TLS_FAILED", ExitUnreachable)

	CodeHostTimeout  = def("HOST_TIMEOUT", ExitTimeout)  // a host or DNS server that did not answer in time
	CodeQueryTimeout = def("QUERY_TIMEOUT", ExitTimeout) // a JSONPath or XPath query that ran past --timeout

	CodeHTTPDenied = def("HTTP_DENIED", ExitDenied) // used by `network domain list`
	CodeSMTPFailed = def("SMTP_FAILED", ExitDenied) // a mail server that refused a step of `network email test`, or does not speak SMTP

	CodeNeedsPerson     = def("NEEDS_PERSON", ExitRequired)
	CodeConfirmRequired = def("CONFIRM_REQUIRED", ExitRequired)
	CodeSafetySetting   = reserved("SAFETY_SETTING", ExitRequired) // `update` to an older version

	CodeRunWaitTimeout = def("RUN_WAIT_TIMEOUT", ExitTimeout) // a long run still going after --wait

	CodeOutputExists = def("OUTPUT_EXISTS", ExitExists)

	CodeCommandFailed = def("COMMAND_FAILED", ExitFailed)
	CodeWriteFailed   = def("WRITE_FAILED", ExitFailed)
	CodeReadFailed    = def("READ_FAILED", ExitFailed)
	CodeHashMismatch  = def("HASH_MISMATCH", ExitFailed)
	CodeCancelled     = def("CANCELLED", ExitFailed) // a run stopped by Ctrl-C, SIGTERM or SIGHUP
)

// E builds a typed error. The exit code comes from the catalogue.
func E(c Code, hint, format string, a ...any) *Error {
	return &Error{Code: c.Name, Message: fmt.Sprintf(format, a...), Hint: hint, Exit: c.Exit}
}
