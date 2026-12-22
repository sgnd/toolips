package cli

import (
	"errors"
	"net/http"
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
		Long: "Check a host's TLS certificate: expiry, chain and protocol. It connects to the host you name.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res := secx.CheckTLS(args[0], port, timeout)
			if !res.OK {
				code := out.CodeTLSFailed
				if res.Dial {
					code = out.CodeHostUnreachable
				}
				return softFail(cmd, res, out.E(code, "check the host, the port and the network", "%s", res.Error))
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&port, "port", "443", "TCP port")
	addTimeout(cmd, &timeout)
	return cmd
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
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			showArgAs(args[0], secx.WithoutUserinfo(args[0]))
			res, err := secx.ShowHTTP(args[0], 0)
			if errors.Is(err, secx.ErrURL) || errors.Is(err, secx.ErrURLUnreadable) {
				return out.Usage("%v", err)
			}
			if err != nil {
				return softFail(cmd, httpFailOut{URL: res.URL}, out.E(out.CodeHostUnreachable, "check the URL and the network", "%s", err))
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
	cmd := &cobra.Command{
		Long: "List the certificates the public certificate transparency logs hold for a domain (crt.sh).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := &http.Client{Timeout: 30 * time.Second}
			res := secx.SearchCT(args[0], client, baseURL)
			if res.Error != "" {
				code := out.CodeHostUnreachable
				if strings.HasPrefix(res.Error, "HTTP ") {
					code = out.CodeHTTPDenied
				}
				return softFail(cmd, res, out.E(code, "check the domain and the network", "%s", res.Error))
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&baseURL, "api", "", "CT API base URL (default https://crt.sh/)")
	return cmd
}

// dnsLookup runs the lookup both DNS commands share and maps its failure.
func dnsLookup(cmd *cobra.Command, domain, server string, timeout time.Duration) (secx.DNSCheck, error) {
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
		return res, softFail(cmd, dnsFailOut{Domain: res.Domain}, out.E(code, hint, "%s", res.Error))
	}
	return res, nil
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
