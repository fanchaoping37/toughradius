package portalweb

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
)

var macPattern = regexp.MustCompile(`^([0-9a-fA-F]{2}[:-]){5}[0-9a-fA-F]{2}$`)

// RedirectParams is the subset of NAS redirect parameters the hosted login
// page needs. Vendors use different names for the same values, so all common
// aliases are accepted and normalized into one internal form.
type RedirectParams struct {
	UserIP    string
	NASAddr   string
	MAC       string
	SSID      string
	ReturnURL string
}

func firstValue(values url.Values, keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(values.Get(key)); v != "" {
			return v
		}
	}
	return ""
}

// RemoteIPv4 extracts the client IPv4 address from a Go RemoteAddr value.
// Proxy headers are intentionally ignored: the Portal protocol identifies a
// user by the IP the NAS observes, and a browser-supplied header must not be
// able to change that identity.
func RemoteIPv4(remote string) (string, error) {
	host := strings.TrimSpace(remote)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return "", errors.New("portal-web: client address is not a valid IPv4 address")
	}
	if ip.To4() == nil {
		// IPv6 loopback is normalized for local smoke tests; Portal V2
		// itself remains IPv4-only.
		if ip.IsLoopback() {
			return "127.0.0.1", nil
		}
		return "", errors.New("portal-web: client address is not a valid IPv4 address")
	}
	return ip.To4().String(), nil
}

// safeReturnURL accepts only same-site relative URLs. It prevents a NAS
// redirect parameter from turning the login page into an open redirect.
func safeReturnURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" {
		return ""
	}
	return u.RequestURI()
}

// ParseRedirect normalizes redirect parameters supplied by the NAS. The
// client IP always comes from the TCP connection; a query hint is only used
// when trustHint is explicitly enabled (for example when the deployment sits
// behind a trusted reverse proxy or the NAS redirects a NATed client).
func ParseRedirect(values url.Values, remote string, trustHint bool) (*RedirectParams, error) {
	clientIP, err := RemoteIPv4(remote)
	if err != nil {
		return nil, err
	}
	hint := firstValue(values, "user_ip", "wlanuserip", "userip", "client_ip", "ip")
	userIP := clientIP
	if hint != "" {
		hinted, err := RemoteIPv4(hint)
		if err != nil {
			return nil, errors.New("portal-web: invalid user IP in redirect URL")
		}
		if hinted != clientIP {
			if !trustHint {
				return nil, errors.New("portal-web: redirect client IP does not match the requesting address")
			}
			userIP = hinted
		}
	}

	nasAddr := firstValue(values, "nas_addr", "nasip", "nas_ip", "wlanacip", "ac-ip", "acip", "ac_addr")
	if nasAddr == "" {
		return nil, errors.New("portal-web: redirect URL does not identify a NAS address")
	}
	if len(nasAddr) > 128 || strings.ContainsAny(nasAddr, "\r\n\t ") {
		return nil, errors.New("portal-web: invalid NAS address in redirect URL")
	}

	mac := firstValue(values, "mac", "usermac", "user_mac", "wlanusermac", "client_mac")
	if mac != "" {
		if len(mac) > 32 || !macPattern.MatchString(mac) {
			mac = "" // malformed MAC is harmless: the RADIUS session is keyed by IP
		} else {
			mac = strings.ToUpper(mac)
		}
	}

	return &RedirectParams{
		UserIP:    userIP,
		NASAddr:   nasAddr,
		MAC:       mac,
		SSID:      firstValue(values, "ssid", "wlanssid", "wlan_ssid"),
		ReturnURL: safeReturnURL(firstValue(values, "url", "return", "redirect", "origurl", "target_url")),
	}, nil
}
