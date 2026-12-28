package netguard

import (
	"net/netip"
	"strings"
)

// The IANA special-purpose address registries and multicast. Blocks are
// refused whole, even where a part is globally reachable: those parts
// serve protocols, not web servers.
//
// https://www.iana.org/assignments/iana-ipv4-special-registry
// https://www.iana.org/assignments/iana-ipv6-special-registry
var refused = prefixes(
	"0.0.0.0/8",       // this network
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // carrier-grade NAT
	"127.0.0.0/8",     // loopback
	"169.254.0.0/16",  // link-local, cloud metadata
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // protocol assignments
	"192.0.2.0/24",    // documentation
	"192.31.196.0/24", // AS112
	"192.52.193.0/24", // AMT
	"192.88.99.0/24",  // 6to4 relays
	"192.168.0.0/16",  // private
	"192.175.48.0/24", // AS112
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"224.0.0.0/4",     // multicast
	"240.0.0.0/4",     // reserved, broadcast

	// Azure's virtual public address for its platform services, among
	// them the metadata of the virtual machine. It is in no registry.
	"168.63.129.16/32",

	// Within 2000::/3; publicAddr refuses everything outside it.
	"2001::/23",         // protocol assignments, Teredo, benchmarking, ORCHID
	"2001:db8::/32",     // documentation
	"2002::/16",         // 6to4, which embeds an IPv4 address
	"2620:4f:8000::/48", // AS112
	"3fff::/20",         // documentation
)

// All global unicast addresses assigned so far. Outside it are loopback,
// link-local, unique local and multicast addresses, and the IPv4-mapped,
// IPv4-compatible and NAT64 forms of IPv4 addresses.
var globalUnicast6 = netip.MustParsePrefix("2000::/3")

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func publicAddr(a netip.Addr) bool {
	if !a.IsValid() || a.Zone() != "" || (a.Is6() && !globalUnicast6.Contains(a)) {
		return false
	}
	for _, p := range refused {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Top-level domains that are not part of the public DNS.
var privateDomains = map[string]bool{
	"alt": true, "arpa": true, "example": true, "internal": true, "invalid": true,
	"local": true, "localhost": true, "onion": true, "test": true,
}

// publicName reports whether a name can belong to a public server. Names
// such as "postgres" are refused without a lookup, so that the answer
// doesn't tell whether an internal host of that name exists.
func publicName(host string) bool {
	i := strings.LastIndexByte(host, '.')
	return i > 0 && !privateDomains[host[i+1:]]
}
