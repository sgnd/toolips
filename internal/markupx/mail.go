package markupx

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"unicode/utf8"

	"github.com/sgnd/toolips/internal/netx"
	"github.com/sgnd/toolips/internal/webx"
)

// Limits of the mail commands: the largest message read, the most MIME
// parts and the deepest nesting of parts, the most attachments written,
// and the most bytes of body text shown.
const (
	MaxMessage     = 64 << 20
	MaxParts       = 1000
	maxPartDepth   = 16
	MaxAttachments = 500
	MaxBodyText    = 1 << 20
)

// ErrMessage is input that cannot be read as a mail message; its text says
// why.
var ErrMessage = errors.New("mail message")

type messageError struct{ msg string }

func (e messageError) Error() string        { return e.msg }
func (e messageError) Is(target error) bool { return target == ErrMessage }

// Message is what a mail message holds: its header (as network email read
// shows it), its text, and its attachments.
type Message struct {
	*netx.Headers
	// TextFrom is the part the text came from: text/plain, or text/html
	// converted to Markdown; empty when the message has no text.
	TextFrom    string       `json:"text_from"`
	Text        string       `json:"text"`
	TextCut     bool         `json:"text_cut,omitempty"`
	Parts       int          `json:"parts"`
	Attachments []Attachment `json:"attachments"`
}

// Attachment is one file in a message: its name as the message gives it,
// its media type and its size once decoded.
type Attachment struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int    `json:"size"`
	// Inline is a part shown in the text, such as a picture of an HTML
	// mail, rather than a file attached to it.
	Inline bool   `json:"inline,omitempty"`
	data   []byte // the decoded content
}

// Data is the decoded content of the attachment.
func (a Attachment) Data() []byte { return a.data }

// ReadMessage reads b as one mail message (RFC 5322, with MIME parts).
// Each part is read as a stream. Only withData keeps the decoded content of
// the attachments (see Attachment.Data); without it an attachment is only
// counted, so a large message needs little more memory than its own bytes.
func ReadMessage(b []byte, withData bool) (*Message, error) {
	if len(b) > MaxMessage {
		return nil, messageError{fmt.Sprintf("the message is over %d MiB", MaxMessage>>20)}
	}
	h, err := netx.ReadHeaders(b)
	if err != nil {
		return nil, messageError{strings.Replace(err.Error(), "neither mail headers nor a DMARC report", "not a mail message", 1)}
	}
	msg, err := mail.ReadMessage(bytes.NewReader(b))
	if err != nil {
		return nil, messageError{"the message cannot be read: " + err.Error()}
	}
	m := &Message{Headers: h, Attachments: []Attachment{}}
	w := &walker{m: m, keep: withData}
	if err := w.part(textproto.MIMEHeader(msg.Header), msg.Body, 0); err != nil {
		return nil, err
	}
	switch {
	case w.plain != nil:
		m.TextFrom, m.Text = "text/plain", string(w.plain)
	case w.html != nil:
		doc, err := webx.Parse(w.html)
		if err == nil {
			m.TextFrom, m.Text = "text/html", webx.MarkdownDocument(doc)
		}
	}
	if len(m.Text) > MaxBodyText {
		cut := MaxBodyText
		for cut > 0 && !utf8.RuneStart(m.Text[cut]) {
			cut--
		}
		m.Text, m.TextCut = m.Text[:cut], true
	}
	return m, nil
}

// walker goes through the parts of a message, keeping the first text/plain
// and text/html body and every attachment.
type walker struct {
	m           *Message
	plain, html []byte
	keep        bool // keep the content of attachments
}

func (w *walker) part(hdr textproto.MIMEHeader, body io.Reader, depth int) error {
	w.m.Parts++
	if w.m.Parts > MaxParts {
		return messageError{fmt.Sprintf("the message has more than %d parts", MaxParts)}
	}
	ct := hdr.Get("Content-Type")
	if ct == "" {
		ct = "text/plain"
	}
	media, params, err := mime.ParseMediaType(ct)
	if err != nil {
		media, params = "application/octet-stream", nil
	}
	if strings.HasPrefix(media, "multipart/") && params["boundary"] != "" {
		if depth >= maxPartDepth {
			return messageError{fmt.Sprintf("the parts of the message nest more than %d deep", maxPartDepth)}
		}
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextRawPart()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return messageError{"a part of the message cannot be read: " + err.Error()}
			}
			if err := w.part(p.Header, p, depth+1); err != nil {
				return err
			}
		}
	}
	disp, dparams, _ := mime.ParseMediaType(hdr.Get("Content-Disposition"))
	name := dparams["filename"]
	if name == "" {
		name = params["name"]
	}
	name = decodeName(name)
	isText := media == "text/plain" || media == "text/html"
	dec := decoder(hdr.Get("Content-Transfer-Encoding"), body)
	if disp == "attachment" || name != "" || !isText {
		if media == "message/rfc822" && name == "" {
			name = "message.eml"
		}
		if name == "" {
			name = "attachment"
		}
		a := Attachment{Name: name, Type: media, Inline: disp == "inline"}
		var err error
		if w.keep {
			a.data, err = readPart(dec)
			a.Size = len(a.data)
		} else {
			a.Size, err = countPart(dec)
		}
		if err != nil {
			return err
		}
		w.m.Attachments = append(w.m.Attachments, a)
		return nil
	}
	// Only the first body of each kind is shown; a later one is passed over.
	if (media == "text/plain" && w.plain != nil) || (media == "text/html" && w.html != nil) {
		_, err := countPart(dec)
		return err
	}
	data, err := readPart(dec)
	if err != nil {
		return err
	}
	text := toUTF8(data, params["charset"])
	if media == "text/plain" {
		w.plain = text
	} else {
		w.html = text
	}
	return nil
}

// decoder reads a part's body in its transfer encoding.
func decoder(enc string, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, &spaceless{r: bufio.NewReader(r)})
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	}
	return r
}

// readPart reads a decoded part whole, at most MaxMessage bytes.
func readPart(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxMessage+1))
	if err != nil {
		return nil, messageError{"a part of the message cannot be decoded: " + err.Error()}
	}
	return b, nil
}

// countPart reads a decoded part through and returns its size, keeping
// none of it.
func countPart(r io.Reader) (int, error) {
	n, err := io.Copy(io.Discard, io.LimitReader(r, MaxMessage+1))
	if err != nil {
		return 0, messageError{"a part of the message cannot be decoded: " + err.Error()}
	}
	return int(n), nil
}

// spaceless drops the white space base64 mail bodies carry between lines
// (the decoder drops only line breaks).
type spaceless struct{ r *bufio.Reader }

func (s *spaceless) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		c, err := s.r.ReadByte()
		if err != nil {
			if n > 0 {
				return n, nil
			}
			return 0, err
		}
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			continue
		}
		p[n] = c
		n++
	}
	return n, nil
}

// decodeName decodes RFC 2047 words in a file name; a name it cannot
// decode stays as it is.
func decodeName(s string) string {
	if d, err := new(mime.WordDecoder).DecodeHeader(s); err == nil {
		return d
	}
	return s
}

// toUTF8 is b as UTF-8: Latin-1 and Windows-1252 are converted, and bytes
// that are not UTF-8 in any other charset become U+FFFD.
func toUTF8(b []byte, charset string) []byte {
	switch strings.ToLower(charset) {
	case "iso-8859-1", "latin1", "windows-1252", "cp1252":
		var out bytes.Buffer
		for _, c := range b {
			out.WriteRune(rune(c))
		}
		return out.Bytes()
	}
	return bytes.ToValidUTF8(b, []byte("\uFFFD"))
}
