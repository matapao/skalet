//go:build !first

package web

import "net/netip"

// Private reports whether a remote address ("host:port", as http.Request.RemoteAddr has it) is this device, or on a
// private or link-local network: loopback, 10/8, 172.16/12, 192.168/16, 169.254/16, fc00::/7, fe80::/10. The guests'
// listeners (the door, the apps' lan fronts) admit no other; a build without the network part has none.
func Private(remote string) bool {
	address, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	ip := address.Addr().Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}
