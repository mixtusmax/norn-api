package security

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var (
	ErrBlockedSSRF = errors.New("upstream address blocked by SSRF protection")
	ErrInvalidURL  = errors.New("invalid upstream URL")
)

var blockedCIDRs = mustParsePrefixes([]string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.168.0.0/16",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"::/128",
	"::1/128",
	"fc00::/7",
	"fe80::/10",
	"ff00::/8",
})

func mustParsePrefixes(raw []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

// ValidateUpstreamURL validates scheme, host, and literal IP rules for a configured upstream BaseURL.
func ValidateUpstreamURL(rawURL string, allowPrivate []netip.Prefix) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return nil, fmt.Errorf("%w: only http/https schemes allowed", ErrInvalidURL)
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("%w: missing host", ErrInvalidURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: embedded credentials in URL are forbidden", ErrInvalidURL)
	}
	host := u.Hostname()
	if addr, err := netip.ParseAddr(host); err == nil {
		if !IsAllowedAddr(addr, allowPrivate) {
			return nil, fmt.Errorf("%w: %s", ErrBlockedSSRF, host)
		}
	}
	return u, nil
}

// IsAllowedAddr returns true if addr is either public or explicitly matched by allowPrivate.
func IsAllowedAddr(addr netip.Addr, allowPrivate []netip.Prefix) bool {
	addr = addr.Unmap()
	for _, pfx := range allowPrivate {
		if pfx.Contains(addr) {
			return true
		}
	}
	for _, pfx := range blockedCIDRs {
		if pfx.Contains(addr) {
			return false
		}
	}
	return addr.IsValid() && !addr.IsLoopback() && !addr.IsPrivate() && !addr.IsLinkLocalUnicast() && !addr.IsLinkLocalMulticast() && !addr.IsUnspecified()
}

// NewSSRFProtectedClient builds an *http.Client that enforces resolved-IP CIDR checks right before TCP connect
// (defeating DNS Rebinding) and blocks HTTP redirect bounces.
func NewSSRFProtectedClient(allowPrivate []netip.Prefix, timeout time.Duration) *http.Client {
	return NewSSRFProtectedClientWithHeaderTimeout(allowPrivate, timeout, 120*time.Second)
}

// NewSSRFProtectedClientWithHeaderTimeout builds an SSRF-hardened *http.Client with an explicit
// ResponseHeaderTimeout so stalled upstreams cannot pin goroutines & prompt buffers indefinitely.
func NewSSRFProtectedClientWithHeaderTimeout(allowPrivate []netip.Prefix, timeout, headerTimeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: invalid dial address", ErrBlockedSSRF)
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("%w: unparseable resolved IP", ErrBlockedSSRF)
			}
			if !IsAllowedAddr(addr, allowPrivate) {
				return fmt.Errorf("%w: resolved IP %s denied", ErrBlockedSSRF, addr.Unmap().String())
			}
			return nil
		},
	}

	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          2048,
		MaxIdleConnsPerHost:   512,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: headerTimeout,
		ExpectContinueTimeout: 1 * time.Second,
		WriteBufferSize:       32 << 10,
		ReadBufferSize:        32 << 10,
	}

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ValidateModelID strictly validates a model name to prevent path traversal, query smuggling, or header injection.
func ValidateModelID(model string) error {
	m := strings.TrimSpace(model)
	if len(m) == 0 || len(m) > 128 {
		return errors.New("model id must be 1..128 characters")
	}
	if strings.Contains(m, "..") {
		return errors.New("model id must not contain path traversal")
	}
	for i := 0; i < len(m); i++ {
		c := m[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-' || c == ':' || c == '/' || c == '@'
		if !ok {
			return fmt.Errorf("model id contains forbidden character %q", c)
		}
	}
	return nil
}

// MatchPattern checks exact or trailing-wildcard ("prefix*") matching without arbitrary regex (prevents ReDoS).
func MatchPattern(patterns []string, target string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	for _, raw := range patterns {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "*" || p == t {
			return true
		}
		if strings.HasSuffix(p, "*") && strings.HasPrefix(t, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}
