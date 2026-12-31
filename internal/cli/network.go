package cli

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/secx"
)

func tlsCheck() *cobra.Command {
	var port string
	var timeout time.Duration
	cmd := &cobra.Command{
		Long: `Check a host's TLS certificate: expiry, chain and protocol. It connects to
the host you name.
A certificate this machine does not trust (self-signed, a private CA,
another name, expired) is TLS_FAILED (exit 4), and the answer still shows
its dates, subject and issuer (data.untrusted is true).
The host may be a name, host:port or an https:// URL; a port there wins over
the default of --port.`,
		Example: `  toolips network tls check example.com
  toolips network tls check mail.example.com --port 993`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, p, err := tlsTarget(args[0], port, cmd.Flags().Changed("port"))
			if err != nil {
				return err
			}
			if err := requireName(host, "host"); err != nil {
				return err
			}
			res := secx.CheckTLS(host, p, timeout)
			if !res.OK {
				code := out.CodeTLSFailed
				if res.Dial {
					code = out.CodeHostUnreachable
				}
				if res.Untrusted {
					return softFail(cmd, res, out.E(out.CodeTLSFailed, "an internal host often uses its own CA: the certificate above is what it sent; trust its CA on this machine for a clean check", "%s", res.Error))
				}
				return softFail(cmd, res, netErr(cmd, res.Err, code, "check the host, the port and the network", res.Error))
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&port, "port", "443", "TCP port")
	addTimeout(cmd, &timeout)
	return cmd
}

// tlsTarget reads the host of `tls check`: a name, host:port, or an https
// URL, whose port wins over the default of --port. A port in the host that
// differs from a --port given is a usage error.
func tlsTarget(arg, port string, portSet bool) (string, string, error) {
	host, p := arg, ""
	if strings.Contains(arg, "://") {
		u, err := url.Parse(arg)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" {
			return "", "", out.Usage("%s is not an https URL", arg).WithHint("give a host name, host:port or an https:// URL")
		}
		host, p = u.Hostname(), u.Port()
	} else if h, pp, err := net.SplitHostPort(arg); err == nil {
		host, p = h, pp
	}
	switch {
	case p == "":
		return host, port, nil
	case portSet && p != port:
		return "", "", out.Usage("%s names port %s, --port names %s", arg, p, port).WithHint("give the port once")
	}
	return host, p, nil
}

func httpShow() *cobra.Command {
	return &cobra.Command{
		Long: `Show the status and the response headers of a URL, and each redirect on the
way. It connects to the URL you name and follows up to 4 redirects, also to
other hosts. A URL without a scheme gets https://; only http and https are
fetched.

A redirect to an internal address (loopback, private, link-local, unique local,
CGNAT or 0.0.0.0/8, also carried inside an IPv6 address), or to the host and
port of a proxy, is followed only when the first request was answered from
such an address, as when you look at a local server.
HTTP_PROXY and HTTPS_PROXY are used when set. Through a proxy, the first
request counts as local only when the URL names such an address, and any
other host name in a redirect is not checked: the proxy resolves it, not
toolips.

The whole request has 15 seconds. At most 64 KiB of response headers are
read; more stops the request. At most 100 header values are shown, each up
to 2048 bytes with a name of up to 256 bytes; a longer value or name is cut
and marked. At most 64 KiB of the body is read, then dropped. A user name
and password in the URL are sent, and not shown. A text that cannot be read
as a URL is not shown at all.`,
		Example: `  toolips network http show https://example.com
  toolips network http show example.com -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			showArgAs(args[0], secx.WithoutUserinfo(args[0]))
			res, err := secx.ShowHTTP(args[0], 0)
			if errors.Is(err, secx.ErrURL) || errors.Is(err, secx.ErrURLUnreadable) {
				return out.Usage("%v", err)
			}
			if err != nil {
				e := urlErr(cmd, args[0], err)
				if e.Code == out.CodeTLSFailed.Name && !strings.Contains(args[0], "://") {
					e.Hint = "no scheme was given, so https:// was used; " + e.Hint
				}
				return softFail(cmd, httpFailOut{URL: res.URL}, e)
			}
			return done(cmd, res)
		},
	}
}

// httpFailOut is what `network http show` returns on a failure: the URL only.
type httpFailOut struct {
	URL string `json:"url"`
}

func (h httpFailOut) Text() string { return "" }

func domainList() *cobra.Command {
	var baseURL string
	var timeout time.Duration
	cmd := &cobra.Command{
		Long: `List the certificates the public certificate transparency logs hold for a
domain (crt.sh). The log is slow for large domains, so --timeout is 30
seconds unless you give it.`,
		Example: `  toolips network domain list example.com
  toolips network domain list example.com --timeout 60s -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireName(args[0], "domain"); err != nil {
				return err
			}
			client := &http.Client{Timeout: timeout}
			res := secx.SearchCT(args[0], client, baseURL)
			if res.Error != "" {
				code := out.CodeHostUnreachable
				if res.Status >= 400 && res.Status < 500 {
					code = out.CodeHTTPDenied
				}
				return softFail(cmd, res, netErr(cmd, res.Err, code, "check the domain and the network", res.Error))
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&baseURL, "api", "", "CT API base URL (default https://crt.sh/)")
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Second, flagDict["timeout"].usage)
	return cmd
}

// dnsLookup runs the lookup both DNS commands share and maps its failure.
func dnsLookup(cmd *cobra.Command, domain, server string, timeout time.Duration) (secx.DNSCheck, error) {
	if err := requireName(domain, "domain"); err != nil {
		return secx.DNSCheck{}, err
	}
	var r secx.Resolver
	if server != "" {
		r = secx.ResolverFor(server)
	}
	res := secx.CheckDNS(domain, r, timeout)
	if res.Error != "" {
		code, hint := out.CodeHostUnreachable, "check the domain, --server and the network"
		if res.NotFound {
			code, hint = out.CodeDomainNotFound, "check the spelling of the domain"
		}
		return res, softFail(cmd, dnsFailOut{Domain: res.Domain}, netErr(cmd, res.Err, code, hint, res.Error))
	}
	return res, nil
}

// requireName refuses an empty host or domain (what names it) before any
// lookup: an empty host would connect to this computer.
func requireName(arg, what string) error {
	if strings.TrimSpace(arg) == "" {
		return out.Usage("the %s is empty", what)
	}
	return nil
}

// urlErr is the error of a command that fetches the URL it was given. A
// server that speaks plain HTTP on an https address is told apart: the hint
// is the command with the http:// address of that server. The port is always
// named, as http:// alone would go to port 80, not to the one that answered.
// The path is that of given, the address the person typed, as the request that
// failed may be another one (robots.txt). It is left out when given has a query,
// which a hint does not repeat, or names another server (a redirect).
func urlErr(cmd *cobra.Command, given string, err error) *out.Error {
	if u := new(url.Error); errors.Is(err, http.ErrSchemeMismatch) && errors.As(err, &u) {
		if pu, perr := url.Parse(u.URL); perr == nil && pu.Hostname() != "" {
			host := hostPort(pu)
			path := ""
			if raw, gerr := secx.HTTPURL(given); gerr == nil {
				gu, _ := url.Parse(raw) // HTTPURL has parsed it
				if strings.EqualFold(hostPort(gu), host) && gu.RawQuery == "" && !gu.ForceQuery && gu.EscapedPath() != "/" {
					path = gu.EscapedPath()
				}
			}
			return out.E(out.CodeHostUnreachable, "give the address with http://: run `"+cmd.CommandPath()+" "+shellQuote("http://"+host+path)+"`",
				"%s answers in plain HTTP, not HTTPS", host)
		}
	}
	return netErr(cmd, err, out.CodeHostUnreachable, "check the URL and the network", err.Error())
}

// hostPort is the host and port u goes to, the port of its scheme when it
// names none.
func hostPort(u *url.URL) string {
	port := u.Port()
	switch {
	case port != "":
	case u.Scheme == "http":
		port = "80"
	default:
		port = "443"
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// netErr is the error of a network command: what classify knows of err (a
// host that did not answer in time), else code with hint and the message
// msg. A timeout hint names --timeout where the command has it.
func netErr(cmd *cobra.Command, err error, code out.Code, hint, msg string) *out.Error {
	var cve *tls.CertificateVerificationError
	if errors.As(err, &cve) {
		host := "HOST"
		if len(cve.UnverifiedCertificates) > 0 && len(cve.UnverifiedCertificates[0].DNSNames) > 0 {
			host = cve.UnverifiedCertificates[0].DNSNames[0]
		}
		if u := new(url.Error); errors.As(err, &u) {
			if pu, perr := url.Parse(u.URL); perr == nil && pu.Host != "" {
				host = pu.Host
			}
		}
		return out.E(out.CodeTLSFailed, "an internal host often uses its own CA: run `toolips network tls check "+host+"` to see the certificate it sent", "the certificate is not trusted on this machine: %v", cve.Err)
	}
	if e, ok := classify(err); ok {
		if e.Code == out.CodeHostTimeout.Name && cmd.Flags().Lookup("timeout") != nil {
			e.Hint = "the host did not answer in time: check the host and the network, or raise --timeout"
		}
		return e
	}
	return out.E(code, hint, "%s", msg)
}

type dnsFailOut struct {
	Domain string `json:"domain"`
}

func (d dnsFailOut) Text() string { return "" }

func dnsShow() *cobra.Command {
	var server string
	var timeout time.Duration
	cmd := &cobra.Command{
		Long: `Show the A, AAAA, MX, SPF and DMARC records of a domain. It asks the system's
DNS resolver, or --server. To see which mail records are missing or
published more than once, use "toolips network email check".`,
		Example: `  toolips network dns show example.com
  toolips network dns show example.com --server 1.1.1.1`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := dnsLookup(cmd, args[0], server, timeout)
			if err != nil {
				return err
			}
			return done(cmd, dnsShowOut{res})
		},
	}
	addDNSFlags(cmd, &server, &timeout)
	return cmd
}

// dnsShowOut is what `network dns show` returns: the records, no findings.
type dnsShowOut struct{ c secx.DNSCheck }

func (d dnsShowOut) Text() string { return d.c.RecordsText() }

func (d dnsShowOut) MarshalJSON() ([]byte, error) {
	return marshalNoEscape(struct {
		Domain string        `json:"domain"`
		A      []string      `json:"a"`
		AAAA   []string      `json:"aaaa"`
		MX     []secx.MXHost `json:"mx"`
		SPF    []string      `json:"spf"`
		DMARC  string        `json:"dmarc,omitempty"`
	}{d.c.Domain, d.c.A, d.c.AAAA, d.c.MX, d.c.SPF, d.c.DMARC})
}

func emailCheck() *cobra.Command {
	var server string
	var timeout time.Duration
	cmd := &cobra.Command{
		Long: `Show the MX, SPF and DMARC records of a domain, and state in data.problems
which of them is missing, when there is more than one SPF record, and when
the DMARC policy is p=none, with what the RFC says that asks for. It asks
the system's DNS resolver, or --server. The command succeeds whatever it
finds; a lookup that fails (the DMARC one too) fails the command, so a
fact is never stated about a record that could not be read.`,
		Example: `  toolips network email check example.com
  toolips network email check example.com --server 1.1.1.1`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := dnsLookup(cmd, args[0], server, timeout)
			if err != nil {
				return err
			}
			return done(cmd, emailCheckOut{res})
		},
	}
	addDNSFlags(cmd, &server, &timeout)
	return cmd
}

func addDNSFlags(cmd *cobra.Command, server *string, timeout *time.Duration) {
	cmd.Flags().StringVar(server, "server", "", "DNS server to ask, as host or host:port (default: the system resolver)")
	addTimeout(cmd, timeout)
}

// emailCheckOut is what `network email check` returns: the mail records and
// the facts stated about them.
type emailCheckOut struct{ c secx.DNSCheck }

func (d emailCheckOut) Text() string { return d.c.MailText() }

func (d emailCheckOut) MarshalJSON() ([]byte, error) {
	return marshalNoEscape(struct {
		Domain   string        `json:"domain"`
		MX       []secx.MXHost `json:"mx"`
		SPF      []string      `json:"spf"`
		DMARC    string        `json:"dmarc,omitempty"`
		Problems []string      `json:"problems"`
	}{d.c.Domain, d.c.MX, d.c.SPF, d.c.DMARC, d.c.Problems})
}
