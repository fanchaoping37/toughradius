package portalweb

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
)

var (
	macPattern      = regexp.MustCompile(`^([0-9a-fA-F]{2}[:-]){5}[0-9a-fA-F]{2}$`)
	macPlainPattern = regexp.MustCompile(`^[0-9a-fA-F]{12}$`)
	macCiscoPattern = regexp.MustCompile(`^([0-9a-fA-F]{4}\.){2}[0-9a-fA-F]{4}$`)
	profilePattern  = regexp.MustCompile(`^/index(v[0-9]{1,3})?$`)
)

// RedirectParams is the subset of NAS redirect parameters the hosted login
// page needs. Vendors use different names for the same values, so all common
// aliases are accepted and normalized into one internal form.
//
// Two entry modes are supported:
//
//   - Pushed: the NAS intercepted an HTTP request and 302-redirected the
//     browser to the login page URL with nasip / wlanuserip / usermac / ssid /
//     url parameters. Terminal information comes from the URL.
//   - Direct: the user typed the login page URL (e.g. /index or /indexv1)
//     themselves; the NAS did not intercept or push anything. There are no
//     terminal parameters, so the terminal IP MUST come from the TCP source
//     address and the target NAS is identified by the page path (profile).
type RedirectParams struct {
	UserIP    string
	NASAddr   string
	MAC       string
	SSID      string
	ReturnURL string
	Profile   string // login page path used as a NAS selector, e.g. /indexv1
	Pushed    bool   // NAS redirect parameters were present
	IPFromURL bool   // UserIP was taken from a NAS-pushed URL hint (may differ from TCP source)
}

// ParseOptions controls which client-IP hints are trusted.
type ParseOptions struct {
	// TrustHint allows a URL-supplied terminal IP to override the TCP source
	// address for DIRECT visits (reverse proxy / NAT deployments).
	TrustHint bool
	// TrustRedirectUserIP makes a NAS-pushed wlanuserip / uaddress
	// authoritative even when it differs from the TCP source address.
	TrustRedirectUserIP bool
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

func trustedProxyAddress(ip string, trustedProxies []string) (bool, error) {
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() == nil {
		return false, errors.New("portal-web: invalid proxy peer address")
	}
	matched := false
	for _, raw := range trustedProxies {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			_, network, err := net.ParseCIDR(entry)
			if err != nil || network.IP.To4() == nil {
				return false, errors.New("portal-web: trusted proxy CIDR must be valid IPv4")
			}
			if network.Contains(parsed) {
				matched = true
			}
			continue
		}
		proxyIP := net.ParseIP(entry)
		if proxyIP == nil || proxyIP.To4() == nil {
			return false, errors.New("portal-web: trusted proxy address must be valid IPv4")
		}
		if proxyIP.To4().Equal(parsed.To4()) {
			matched = true
		}
	}
	return matched, nil
}

// ResolveClientIPv4 resolves the browser's IPv4 address from the TCP peer.
// X-Forwarded-For is considered only when the immediate TCP peer matches an
// explicitly configured trusted proxy. The chain is walked right-to-left so
// untrusted client-supplied prefixes cannot override the address appended by
// the trusted proxy. A trusted proxy request without a valid chain fails closed.
func ResolveClientIPv4(remoteAddr, forwardedFor string, trustedProxies []string) (string, error) {
	peerIP, err := RemoteIPv4(remoteAddr)
	if err != nil {
		return "", err
	}
	trusted, err := trustedProxyAddress(peerIP, trustedProxies)
	if err != nil {
		return "", err
	}
	if !trusted {
		return peerIP, nil
	}
	if strings.TrimSpace(forwardedFor) == "" {
		return "", errors.New("portal-web: trusted proxy request is missing X-Forwarded-For")
	}

	chain := strings.Split(forwardedFor, ",")
	current := peerIP
	for i := len(chain) - 1; i >= 0; i-- {
		isTrusted, err := trustedProxyAddress(current, trustedProxies)
		if err != nil {
			return "", err
		}
		if !isTrusted {
			return current, nil
		}
		current, err = RemoteIPv4(strings.TrimSpace(chain[i]))
		if err != nil {
			return "", errors.New("portal-web: invalid X-Forwarded-For chain")
		}
	}
	isTrusted, err = trustedProxyAddress(current, trustedProxies)
	if err != nil {
		return "", err
	}
	if isTrusted {
		return "", errors.New("portal-web: X-Forwarded-For chain contains no untrusted client address")
	}
	return current, nil
}

// safeReturnURL accepts same-site relative URLs and ordinary http(s)
// absolute URLs pushed by the NAS (the original page the user wanted). It is
// returned to the browser for a client-side jump only — the server never
// follows it — and rejects javascript:/data:/credential-bearing URLs.
func safeReturnURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		u, err := url.Parse(raw)
		if err != nil || u.IsAbs() || u.Host != "" {
			return ""
		}
		return u.RequestURI()
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	if u.User != nil || strings.Contains(u.Host, "@") {
		return ""
	}
	return u.String()
}

func normalizeMAC(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 32 {
		return ""
	}
	switch {
	case macPattern.MatchString(s):
		return strings.ToUpper(strings.ReplaceAll(s, "-", ":"))
	case macPlainPattern.MatchString(s):
		return strings.ToUpper(strings.Join([]string{
			s[0:2], s[2:4], s[4:6], s[6:8], s[8:10], s[10:12],
		}, ":"))
	case macCiscoPattern.MatchString(s):
		flat := strings.ReplaceAll(s, ".", "")
		return strings.ToUpper(strings.Join([]string{
			flat[0:2], flat[2:4], flat[4:6], flat[6:8], flat[8:10], flat[10:12],
		}, ":"))
	default:
		return ""
	}
}

// normalizeProfile accepts only the hosted login page paths so a browser
// cannot use the profile parameter as an arbitrary path/URL injector.
func normalizeProfile(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	s = strings.TrimSuffix(s, "/")
	if !profilePattern.MatchString(s) {
		return ""
	}
	return s
}

var (
	nasIPKeys = []string{
		"nas_addr", "nasip", "nas_ip", "wlanacip", "ac-ip", "acip",
		"ac_addr", "basip", "bas_ip", "nas-ip",
	}
	userIPKeys = []string{
		"user_ip", "wlanuserip", "userip", "client_ip", "ip",
		"uaddress", "user-ipaddress", "user_ipaddress", "wlanuseripv4",
		"wlan_user_ip", "useripaddress",
	}
	macKeys = []string{
		"mac", "usermac", "user_mac", "wlanusermac", "client_mac",
		"umac", "user-mac", "source-mac", "wlanusermac",
	}
	ssidKeys   = []string{"ssid", "wlanssid", "wlan_ssid"}
	returnKeys = []string{
		"url", "return", "redirect", "origurl", "target_url",
		"redirect-url", "userurl", "original-url", "wlanuserurl",
	}
	profileKeys = []string{"profile", "login_path", "page", "entry"}
)

// ParseRedirect normalizes the two supported entry modes.
//
// Pushed mode is detected by the presence of a NAS address parameter. The
// pushed user IP (wlanuserip / uaddress) is authoritative when
// TrustRedirectUserIP is enabled; MAC / SSID / return URL are always taken
// from the pushed URL. Direct mode ignores every user-IP hint and always uses
// the TCP source address, because the user typed the URL and nothing from the
// NAS is available. The page path (Profile) is the NAS selector in that case.
func ParseRedirect(values url.Values, remote string, opts ParseOptions) (*RedirectParams, error) {
	clientIP, err := RemoteIPv4(remote)
	if err != nil {
		return nil, err
	}

	nasAddr := firstValue(values, nasIPKeys...)
	if len(nasAddr) > 128 || strings.ContainsAny(nasAddr, "\r\n\t ") {
		return nil, errors.New("portal-web: invalid NAS address in redirect URL")
	}
	pushed := nasAddr != ""

	hint := firstValue(values, userIPKeys...)
	var hintedIP string
	// Parse a URL-supplied terminal IP only when the deployment explicitly
	// enables that hint for this entry mode. Untrusted hints are ignored
	// completely, including malformed values; RemoteAddr remains authoritative.
	trustHint := (pushed && opts.TrustRedirectUserIP) || (!pushed && opts.TrustHint)
	if hint != "" && trustHint {
		h, err := RemoteIPv4(hint)
		if err != nil {
			return nil, errors.New("portal-web: invalid user IP in redirect URL")
		}
		hintedIP = h
	}

	userIP := clientIP
	ipFromURL := false
	switch {
	case pushed && hintedIP != "" && opts.TrustRedirectUserIP:
		userIP = hintedIP
		ipFromURL = hintedIP != clientIP
	case !pushed && hintedIP != "" && opts.TrustHint:
		userIP = hintedIP
		ipFromURL = hintedIP != clientIP
	default:
		// A mismatched, untrusted hint is ignored rather than rejected: the
		// NAS may push a NATed value while trust is disabled. The TCP source
		// address remains the safe fallback.
	}

	return &RedirectParams{
		UserIP:    userIP,
		NASAddr:   nasAddr,
		MAC:       normalizeMAC(firstValue(values, macKeys...)),
		SSID:      firstValue(values, ssidKeys...),
		ReturnURL: safeReturnURL(firstValue(values, returnKeys...)),
		Profile:   normalizeProfile(firstValue(values, profileKeys...)),
		Pushed:    pushed,
		IPFromURL: ipFromURL,
	}, nil
}
