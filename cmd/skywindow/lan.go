package main

import (
	"fmt"
	"net"
	"net/netip"
)

func listenAddress(ip, port string) (string, netip.Prefix, error) {
	if ip == "" {
		return "127.0.0.1:" + port, netip.Prefix{}, nil
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4() || !addr.IsPrivate() {
		return "", netip.Prefix{}, fmt.Errorf("-lan-ip requires a private IPv4 address")
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", netip.Prefix{}, err
	}
	for _, local := range addrs {
		prefix, err := netip.ParsePrefix(local.String())
		if err == nil && prefix.Addr() == addr && prefix.Bits() > 0 {
			return net.JoinHostPort(ip, port), prefix, nil
		}
	}
	return "", netip.Prefix{}, fmt.Errorf("no local interface with address %s", ip)
}
