package netguard

import (
	"context"
	"errors"
	"log"
	"net"
	"net/netip"
)

// ErrBlockedAddress reports a connection to an address the guard does not allow.
var ErrBlockedAddress = errors.New("target address is not allowed")

// AddressGuard prevents requests to user-supplied URLs from reaching internal services. It
// checks the resolved address right before connecting, so DNS rebinding cannot bypass it.
type AddressGuard struct {
	allowLoopback   bool
	allowPrivate    bool
	blockedPrefixes []netip.Prefix
	// blocked unless private addresses are allowed
	privatePrefixes []netip.Prefix
}

func NewAddressGuard(allowLoopback, allowPrivate bool) *AddressGuard {
	// The guard compares targets with these prefixes and never connects to them, so Sonar's rule
	// against hardcoded IP addresses (go:S1313) does not apply.
	return &AddressGuard{
		allowLoopback: allowLoopback,
		allowPrivate:  allowPrivate,
		privatePrefixes: []netip.Prefix{
			// Carrier-grade NAT range (RFC 6598).
			netip.MustParsePrefix("100.64.0.0/10"), // NOSONAR
			// Deprecated IPv6 site-local range (RFC 3879).
			netip.MustParsePrefix("fec0::/10"), // NOSONAR
		},
		blockedPrefixes: []netip.Prefix{
			// "This network" (RFC 791); 0.0.0.0 reaches the local host on Linux.
			netip.MustParsePrefix("0.0.0.0/8"), // NOSONAR
			// Benchmarking/testing range (RFC 2544).
			netip.MustParsePrefix("198.18.0.0/15"), // NOSONAR
			// IPv4 multicast.
			netip.MustParsePrefix("224.0.0.0/4"), // NOSONAR
			// Reserved IPv4 space.
			netip.MustParsePrefix("240.0.0.0/4"), // NOSONAR
			// Unspecified IPv6 address.
			netip.MustParsePrefix("::/128"),
			// IETF protocol assignments (RFC 6890).
			netip.MustParsePrefix("192.0.0.0/24"), // NOSONAR
			// IPv6 transition prefixes embed IPv4 targets and can reach internal IPv4
			// services through a gateway: IPv4-compatible (RFC 4291), IPv4-translated
			// (RFC 2765), NAT64 (RFC 6052, RFC 8215), Teredo (RFC 4380), and 6to4 (RFC 3056).
			netip.MustParsePrefix("::/96"),           // NOSONAR
			netip.MustParsePrefix("::ffff:0:0:0/96"), // NOSONAR
			netip.MustParsePrefix("64:ff9b::/96"),    // NOSONAR
			netip.MustParsePrefix("64:ff9b:1::/48"),  // NOSONAR
			netip.MustParsePrefix("2001::/32"),       // NOSONAR
			netip.MustParsePrefix("2002::/16"),       // NOSONAR
			// IPv6 documentation prefix.
			netip.MustParsePrefix("2001:db8::/32"),
			// IPv6 multicast.
			netip.MustParsePrefix("ff00::/8"), // NOSONAR
		},
	}
}

func (qq *AddressGuard) IsBlocked(addr netip.Addr) bool {
	// Prefixes contain no address with a zone, but connections to "::%lo" reach the local host.
	addr = addr.Unmap().WithZone("")
	// Checked first because ::1 is also part of the blocked IPv4-compatible prefix.
	if addr.IsLoopback() {
		return !qq.allowLoopback
	}
	if addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() {
		return true
	}
	if addr.IsPrivate() || containsAddr(qq.privatePrefixes, addr) {
		return !qq.allowPrivate
	}

	return containsAddr(qq.blockedPrefixes, addr)
}

// DialContext returns a dial function for http.Transport. The transport must not use a proxy,
// which would resolve the target itself.
func (qq *AddressGuard) DialContext(
	dialer *net.Dialer,
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			log.Println(err)
			return nil, err
		}

		if parsedAddr, err := netip.ParseAddr(host); err == nil {
			if qq.IsBlocked(parsedAddr) {
				return nil, ErrBlockedAddress
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(parsedAddr.String(), port))
		}

		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			log.Println(err)
			return nil, err
		}

		var nilableLastErr error
		for _, ip := range ips {
			addr, ok := netip.AddrFromSlice(ip.IP)
			if !ok {
				continue
			}

			if qq.IsBlocked(addr) {
				nilableLastErr = ErrBlockedAddress
				continue
			}

			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
			if err == nil {
				return conn, nil
			}

			nilableLastErr = err
		}

		if nilableLastErr != nil {
			return nil, nilableLastErr
		}

		return nil, errors.New("no reachable host address")
	}
}

func containsAddr(prefixes []netip.Prefix, addr netip.Addr) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}

	return false
}
