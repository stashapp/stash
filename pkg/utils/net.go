package utils

import (
	"fmt"
	"net"
	"strings"
)

// ParseRemoteIP returns the IP address from an http.Request RemoteAddr (host:port).
// Any IPv6 zone (e.g. fe80::1%eth0) is dropped, since net.IP cannot hold it.
func ParseRemoteIP(remoteAddr string) (net.IP, error) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return nil, fmt.Errorf("error parsing remote address (%s): %w", remoteAddr, err)
	}

	host, _, _ = strings.Cut(host, "%")

	ip := net.ParseIP(host)
	if ip == nil {
		return nil, fmt.Errorf("unable to parse IP address (%s)", host)
	}

	return ip, nil
}
