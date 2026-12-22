package netguard

import (
	"net/netip"
	"testing"
)

func TestAddressGuardBlocksInternalAddressesUnlessAllowed(t *testing.T) {
	for _, tc := range []struct {
		addr            string
		isPublicBlocked bool
		isLocalBlocked  bool
	}{
		{addr: "93.184.216.34"},
		{addr: "2606:2800:220:1:248:1893:25c8:1946"},
		{addr: "127.0.0.1", isPublicBlocked: true},
		{addr: "::1", isPublicBlocked: true},
		{addr: "::ffff:127.0.0.1", isPublicBlocked: true},
		{addr: "10.0.0.5", isPublicBlocked: true},
		{addr: "192.168.1.10", isPublicBlocked: true},
		{addr: "fd00::1", isPublicBlocked: true},
		{addr: "100.64.0.1", isPublicBlocked: true},
		{addr: "fec0::1", isPublicBlocked: true},
		{addr: "::ffff:0:7f00:1", isPublicBlocked: true, isLocalBlocked: true},
		// cloud metadata services stay blocked
		{addr: "169.254.169.254", isPublicBlocked: true, isLocalBlocked: true},
		{addr: "fe80::1", isPublicBlocked: true, isLocalBlocked: true},
		{addr: "0.0.0.0", isPublicBlocked: true, isLocalBlocked: true},
		{addr: "64:ff9b::a00:1", isPublicBlocked: true, isLocalBlocked: true},
		// A zone does not change the target. Linux connects to the local host for "::%lo".
		{addr: "::%lo", isPublicBlocked: true, isLocalBlocked: true},
		{addr: "::1%lo", isPublicBlocked: true},
		{addr: "fec0::1%eth0", isPublicBlocked: true},
		{addr: "64:ff9b::a00:1%eth0", isPublicBlocked: true, isLocalBlocked: true},
	} {
		t.Run(tc.addr, func(t *testing.T) {
			addr := netip.MustParseAddr(tc.addr)
			if got := NewAddressGuard(false, false).IsBlocked(addr); got != tc.isPublicBlocked {
				t.Fatalf("public only guard: blocked = %t, want %t", got, tc.isPublicBlocked)
			}
			if got := NewAddressGuard(true, true).IsBlocked(addr); got != tc.isLocalBlocked {
				t.Fatalf("local guard: blocked = %t, want %t", got, tc.isLocalBlocked)
			}
		})
	}
}
