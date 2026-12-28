package config

import (
	"fmt"
	"net/netip"
	"strings"
)

// proxies parses a list of addresses and networks, separated by commas.
func proxies(v string) ([]netip.Prefix, error) {
	var list []netip.Prefix
	for item := range strings.SplitSeq(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if address, addressErr := netip.ParseAddr(item); addressErr == nil && address.Zone() == "" {
			prefix, err = netip.PrefixFrom(address, address.BitLen()), nil
		}
		// Requests that arrive in IPv6 notation are compared as IPv4.
		if err != nil || prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("%q is not an address like 192.0.2.1 or a network like 192.0.2.0/24", item)
		}
		if prefix.Bits() == 0 {
			return nil, fmt.Errorf("%q would let everybody claim any address", item)
		}
		list = append(list, prefix.Masked())
	}
	return list, nil
}
