//go:build !first

package web

import "testing"

func TestPrivateAddresses(t *testing.T) {
	for remote, private := range map[string]bool{
		"127.0.0.1:5": true, "[::1]:5": true, "10.1.2.3:5": true, "172.20.0.1:5": true, "192.168.1.9:5": true,
		"169.254.0.7:5": true, "[fd00::1]:5": true, "[fe80::1]:5": true, "[::ffff:192.168.1.9]:5": true,
		"8.8.8.8:5": false, "172.32.0.1:5": false, "[2001:db8::1]:5": false, "garbage": false,
	} {
		if got := Private(remote); got != private {
			t.Errorf("%s: got %v", remote, got)
		}
	}
}
