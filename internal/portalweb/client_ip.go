package portalweb

import (
	"errors"
	"net"
	"strings"
)

func parsePeerIP(value string) (net.IP, error) {
	value = strings.TrimSpace(value)
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.Trim(value, "[]")
	ip := net.ParseIP(value)
	if ip == nil {
		return nil, errors.New("portal-web: invalid IP address")
	}
	return ip, nil
}

// RemoteIP returns the TCP peer address without consulting forwarded headers.
func RemoteIP(remoteAddr string) (string, error) {
	ip, err := parsePeerIP(remoteAddr)
	if err != nil {
		return "", err
	}
	return ip.String(), nil
}

func isTrustedProxy(ip net.IP, entries []string) (bool, error) {
	trusted := false
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			_, network, err := net.ParseCIDR(entry)
			if err != nil {
				return false, errors.New("portal-web: invalid trusted proxy CIDR")
			}
			if network.Contains(ip) {
				trusted = true
			}
			continue
		}
		proxyIP := net.ParseIP(entry)
		if proxyIP == nil {
			return false, errors.New("portal-web: invalid trusted proxy IP")
		}
		if proxyIP.Equal(ip) {
			trusted = true
		}
	}
	return trusted, nil
}

// ResolveClientIP resolves the browser address from RemoteAddr. Forwarded
// headers are considered only when the immediate peer is explicitly trusted.
// The chain is walked right-to-left and stops at the first non-trusted hop.
func ResolveClientIP(remoteAddr, forwardedFor string, trustedProxies []string) (string, error) {
	peer, err := parsePeerIP(remoteAddr)
	if err != nil {
		return "", err
	}
	trusted, err := isTrustedProxy(peer, trustedProxies)
	if err != nil {
		return "", err
	}
	if !trusted {
		return peer.String(), nil
	}
	if strings.TrimSpace(forwardedFor) == "" {
		return "", errors.New("portal-web: trusted proxy request is missing X-Forwarded-For")
	}
	chain := strings.Split(forwardedFor, ",")
	current := peer
	for i := len(chain) - 1; i >= 0; i-- {
		trusted, err = isTrustedProxy(current, trustedProxies)
		if err != nil {
			return "", err
		}
		if !trusted {
			return current.String(), nil
		}
		current, err = parsePeerIP(chain[i])
		if err != nil {
			return "", errors.New("portal-web: invalid X-Forwarded-For chain")
		}
	}
	trusted, err = isTrustedProxy(current, trustedProxies)
	if err != nil {
		return "", err
	}
	if trusted {
		return "", errors.New("portal-web: X-Forwarded-For chain contains no untrusted client")
	}
	return current.String(), nil
}
