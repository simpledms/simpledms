package httpx

import (
	"net"
	"net/netip"
	"strings"
)

// RateLimitClientKey returns the key a rate limit counts a client address under. An IPv4
// address stands for itself. An IPv6 address stands for its /64 network, because one
// subscriber usually holds a whole /64 and could otherwise use a new address per request.
// A port is ignored; other values are returned trimmed.
func RateLimitClientKey(clientAddr string) string {
	host := strings.TrimSpace(clientAddr)
	if splitHost, _, err := net.SplitHostPort(host); err == nil {
		host = splitHost
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr.WithZone(""), 64).Masked().String()
}
