package httpx

import "testing"

func TestRateLimitClientKeyGroupsIPv6ByNetwork(t *testing.T) {
	tests := []struct {
		clientAddr string
		want       string
	}{
		{"192.0.2.1", "192.0.2.1"},
		{"192.0.2.1:443", "192.0.2.1"},
		{"::ffff:192.0.2.1", "192.0.2.1"},
		{"2001:db8:1:2::1", "2001:db8:1:2::/64"},
		{"[2001:db8:1:2:ffff::1]:443", "2001:db8:1:2::/64"},
		{"fe80::1%eth0", "fe80::/64"},
		{" unknown ", "unknown"},
	}
	for _, test := range tests {
		if got := RateLimitClientKey(test.clientAddr); got != test.want {
			t.Errorf("RateLimitClientKey(%q) = %q, want %q", test.clientAddr, got, test.want)
		}
	}
}
