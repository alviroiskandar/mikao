package netguard

import (
	"errors"
	"net/netip"
	"testing"
)

// special has every block of the IANA special-purpose registries as of
// December 2026, those that contain others included, and further ranges
// that are not public.
var special = prefixes(
	"0.0.0.0/8", "0.0.0.0/32", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
	"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.0.0/29",
	"192.0.0.8/32", "192.0.0.9/32", "192.0.0.10/32", "192.0.0.170/32",
	"192.0.0.171/32", "192.0.2.0/24", "192.31.196.0/24", "192.52.193.0/24",
	"192.88.99.0/24", "192.88.99.2/32", "192.168.0.0/16", "192.175.48.0/24",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"255.255.255.255/32",

	"::1/128", "::/128", "::ffff:0:0/96", "64:ff9b::/96", "64:ff9b:1::/48",
	"100::/64", "100:0:0:1::/64", "2001::/23", "2001::/32", "2001:1::1/128",
	"2001:1::2/128", "2001:1::3/128", "2001:2::/48", "2001:3::/32",
	"2001:4:112::/48", "2001:10::/28", "2001:20::/28", "2001:30::/28",
	"2001:db8::/32", "2002::/16", "2620:4f:8000::/48", "3fff::/20",
	"5f00::/16", "fc00::/7", "fe80::/10",

	"224.0.0.0/4",     // multicast
	"ff00::/8",        // multicast
	"::/96",           // IPv4-compatible
	"::ffff:0:0:0/96", // IPv4-translated, RFC 2765
	"fec0::/10",       // site-local
	"4000::/3",        // unassigned

	// Compatible, NAT64 and 6to4 forms of a public address
	"::8.8.8.8/128", "64:ff9b::8.8.8.8/128", "2002:808:808::/48",

	// Cloud metadata
	"169.254.169.254/32", "100.100.100.200/32", "192.0.0.192/32",
	"168.63.129.16/32", "fd00:ec2::254/128", "fd20:ce::254/128",
)

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

func TestPublicAddrRefusesSpecialRanges(t *testing.T) {
	for _, p := range special {
		for _, a := range []netip.Addr{p.Addr(), lastAddr(p)} {
			if publicAddr(a) {
				t.Errorf("%v of %v is allowed", a, p)
			}
			// What the dialer is given, and so without DNS or TLS
			err := control(network(a), netip.AddrPortFrom(a, 443).String(), nil)
			if !errors.Is(err, ErrAddressNotAllowed) {
				t.Errorf("control(%v) = %v", a, err)
			}
		}
	}
	for _, a := range []netip.Addr{{}, netip.MustParseAddr("fe80::1%eth0"), netip.MustParseAddr("2606:4700::1%eth0"), netip.MustParseAddr("::ffff:8.8.8.8")} {
		if publicAddr(a) {
			t.Errorf("%v is allowed", a)
		}
	}
}

func TestPublicAddrAllowsNeighboursOfRefusedRanges(t *testing.T) {
	for _, s := range []string{
		"1.0.0.0", "8.8.8.8", "9.255.255.255", "11.0.0.0", "100.63.255.255",
		"100.128.0.0", "126.255.255.255", "128.0.0.0", "169.253.255.255",
		"169.255.0.0", "172.15.255.255", "172.32.0.0", "191.255.255.255",
		"192.0.1.0", "192.0.3.0", "192.167.255.255", "192.169.0.0",
		"198.17.255.255", "198.20.0.0", "223.255.255.255",
		"168.63.129.15", "168.63.129.17",
		"2001:200::", "2001:db7:ffff::", "2001:db9::", "2003::", "2606:4700::1111",
		"2620:4f:7fff::", "2620:4f:8001::", "3fff:1000::",
	} {
		if a := netip.MustParseAddr(s); !publicAddr(a) {
			t.Errorf("%v is refused", a)
		}
	}
}

func TestControlRefusesWhatItCannotRead(t *testing.T) {
	for _, c := range [][2]string{{"tcp4", "8.8.8.8"}, {"tcp4", "name:443"}, {"udp4", "8.8.8.8:443"}, {"unix", "/run/x"}} {
		if err := control(c[0], c[1], nil); !errors.Is(err, ErrAddressNotAllowed) {
			t.Errorf("control(%q) = %v", c, err)
		}
	}
	if err := control("tcp4", "8.8.8.8:443", nil); err != nil {
		t.Errorf("public address: %v", err)
	}
}

func network(a netip.Addr) string {
	if a.Is4() {
		return "tcp4"
	}
	return "tcp6"
}
