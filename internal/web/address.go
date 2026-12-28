package web

import (
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

// addresses finds out which address a request came from.
type addresses struct {
	// proxies are the only ones whose X-Forwarded-For is believed.
	// Anybody can send that header.
	proxies []netip.Prefix
	warn    sync.Once
	log     *slog.Logger
}

// client returns the address of the client. Each proxy appends to the
// header where it got the request from, so the entries are true from the
// right up to the first address that is not a trusted proxy. That one is
// the client; whatever is left of it the client may have made up.
func (a *addresses) client(r *http.Request) netip.Addr {
	address, ok := parseAddress(r.RemoteAddr)
	if !ok { // Not on a network.
		return netip.IPv6Unspecified()
	}
	forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	if !a.trusted(address) {
		if forwarded != "" {
			a.warn.Do(func() {
				a.log.Warn("X-Forwarded-For from an address that is not in MIKAO_TRUSTED_PROXIES was ignored; "+
					"if it is your reverse proxy, all its clients count as one",
					"address", address.String())
			})
		}
		return address
	}
	entries := strings.Split(forwarded, ",")
	for _, entry := range slices.Backward(entries) {
		next, ok := parseAddress(strings.TrimSpace(entry))
		if !ok {
			break
		}
		address = next
		if !a.trusted(address) {
			break
		}
	}
	return address
}

func (a *addresses) trusted(address netip.Addr) bool {
	return slices.ContainsFunc(a.proxies, func(p netip.Prefix) bool { return p.Contains(address) })
}

// parseAddress reads an address with or without a port.
func parseAddress(s string) (netip.Addr, bool) {
	address, err := netip.ParseAddr(s)
	if err != nil {
		withPort, err := netip.ParseAddrPort(s)
		if err != nil {
			return netip.Addr{}, false
		}
		address = withPort.Addr()
	}
	return address.Unmap().WithZone(""), true
}
