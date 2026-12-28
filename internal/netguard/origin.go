package netguard

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// Origin identifies a server. Origins of the same server are equal, and
// Parse gives the same Origin again for what String returns.
type Origin struct {
	scheme string
	host   string // ASCII, lower case; an IPv6 address has no brackets
	port   string
}

// String returns the URL without a final slash, such as
// "https://misskey.example.com".
func (o Origin) String() string { return o.scheme + "://" + o.Host() }

// Host returns the host name, with the port unless it is the default.
func (o Origin) Host() string {
	if o.port != defaultPort(o.scheme) {
		return o.address()
	}
	if strings.Contains(o.host, ":") {
		return "[" + o.host + "]"
	}
	return o.host
}

func (o Origin) address() string { return net.JoinHostPort(o.host, o.port) }

func defaultPort(scheme string) string {
	if scheme == "http" {
		return "80"
	}
	return "443"
}

// Parse reads the URL or bare host name of a server. A bare name means
// HTTPS. The error is ErrInvalidURL, ErrNotHTTPS or ErrAddressNotAllowed.
//
// Servers are named, never given by IP address, unless they are exempt:
// Misskey identifies a server by its host name.
func (g *Guard) Parse(text string) (Origin, error) {
	o, err := parse(text)
	if err != nil {
		return Origin{}, err
	}
	if g.exempt[o.address()] {
		return o, nil
	}
	if _, err := netip.ParseAddr(o.host); err == nil || !publicName(o.host) {
		return Origin{}, ErrAddressNotAllowed
	}
	if o.scheme != "https" {
		return Origin{}, ErrNotHTTPS
	}
	return o, nil
}

// parse checks the form only, not whether the server is allowed.
func parse(text string) (Origin, error) {
	text = strings.TrimSpace(text)
	// User info, query, fragment, escapes and what browsers take for a
	// slash have no place in a server's address.
	if strings.ContainsAny(text, `@?#%\`) {
		return Origin{}, invalid("unexpected character")
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Opaque != "" {
		return Origin{}, invalid("malformed URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return Origin{}, ErrNotHTTPS
	}
	if u.Path != "" && u.Path != "/" {
		return Origin{}, invalid("has a path")
	}
	host, err := parseHost(u.Hostname())
	if err != nil {
		return Origin{}, err
	}
	port := defaultPort(u.Scheme)
	if p := u.Port(); p != "" {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return Origin{}, invalid("bad port")
		}
		port = strconv.FormatUint(n, 10)
	}
	return Origin{scheme: u.Scheme, host: host, port: port}, nil
}

func parseHost(host string) (string, error) {
	if strings.Contains(host, ":") {
		addr, err := netip.ParseAddr(host)
		if err != nil {
			return "", invalid("bad IPv6 address")
		}
		return addr.String(), nil
	}

	// This maps full-width digits and dots to ASCII, so it must come
	// before looking for addresses.
	host, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return "", invalid("bad host name")
	}
	host = strings.TrimSuffix(host, ".")
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.String(), nil
	}
	if len(host) > 253 {
		return "", invalid("host name too long")
	}
	var last string
	for last = range strings.SplitSeq(host, ".") {
		if !validLabel(last) {
			return "", invalid("bad host name")
		}
	}
	// Some programs read "127.1", "2130706433" and "0x7f.1" as IPv4
	// addresses. No top-level domain is a number.
	if strings.Trim(last, "0123456789") == "" || strings.HasPrefix(last, "0x") {
		return "", ErrAddressNotAllowed
	}
	return host, nil
}

func validLabel(s string) bool {
	if s == "" || len(s) > 63 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func invalid(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidURL, reason)
}

// NormalizeHost returns a host name, with its port if that is not the one
// of HTTPS, in the form that Origin has. It says nothing about whether
// mikao may connect there.
func NormalizeHost(text string) (string, error) {
	if strings.Contains(text, "/") {
		return "", invalid("not a host name")
	}
	o, err := parse("https://" + text)
	if err != nil {
		return "", err
	}
	return o.Host(), nil
}
