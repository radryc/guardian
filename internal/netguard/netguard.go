// Package netguard validates server-side outbound HTTP endpoints and guards
// dialing against SSRF targets such as loopback, link-local/metadata,
// unspecified and credential-bearing URLs. Private cluster addresses remain
// allowed so in-cluster pushers and services can still be reached.
package netguard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ValidateURL checks an outbound HTTP(S) base URL without performing DNS
// resolution. It rejects non-http(s) schemes, credential-bearing URLs,
// query/fragment suffixes (which can be abused to reshape appended paths) and
// literal loopback/link-local/metadata/unspecified hosts. Hostnames that pass
// this check are still validated after DNS resolution by DialContext.
func ValidateURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("URL is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("URL must use http or https")
	}
	if parsed.User != nil {
		return fmt.Errorf("URL must not embed credentials")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return fmt.Errorf("URL must not include a query or fragment")
	}
	if parsed.Opaque != "" {
		return fmt.Errorf("invalid URL")
	}
	host := strings.TrimSpace(parsed.Hostname())
	if host == "" {
		return fmt.Errorf("URL host is required")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if forbiddenHostname(host) {
		return fmt.Errorf("URL host is not allowed")
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && IsForbiddenIP(ip) {
		return fmt.Errorf("URL address is not allowed")
	}
	return nil
}

func forbiddenHostname(host string) bool {
	switch host {
	case "localhost", "ip6-localhost", "ip6-loopback",
		"metadata", "metadata.google.internal", "metadata.goog", "instance-data",
		"metadata.azure.internal":
		return true
	}
	if strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".metadata.google.internal") {
		return true
	}
	return false
}

// IsForbiddenIP reports whether an IP is a loopback, link-local, metadata,
// multicast or unspecified address that server-side requests must not reach.
func IsForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		if v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsLinkLocalMulticast() ||
			v4.IsUnspecified() || v4.IsMulticast() {
			return true
		}
		// Cloud metadata endpoints that live outside link-local.
		if v4.Equal(net.IPv4(100, 100, 100, 200)) || v4.Equal(net.IPv4(192, 0, 0, 192)) {
			return true
		}
		return false
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if ip.Equal(net.ParseIP("fd00:ec2::254")) {
		return true
	}
	return false
}

// DialContext returns a net.Dialer DialContext function that resolves the
// destination host, rejects any forbidden resolved address, and dials the
// validated IP directly to prevent DNS rebinding to loopback/metadata.
func DialContext(base *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if base == nil {
		base = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid destination address")
		}
		ips, err := resolveIPs(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("destination address could not be resolved")
		}
		for _, ip := range ips {
			if IsForbiddenIP(ip) {
				return nil, fmt.Errorf("destination address is not allowed")
			}
		}
		var lastErr error
		for _, ip := range ips {
			dialNetwork := network
			if network == "tcp" || network == "tcp4" || network == "tcp6" {
				if ip.To4() != nil {
					dialNetwork = "tcp4"
				} else {
					dialNetwork = "tcp6"
				}
			}
			conn, dialErr := base.DialContext(ctx, dialNetwork, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("destination address could not be reached")
		}
		return nil, lastErr
	}
}

func resolveIPs(ctx context.Context, host string) ([]net.IP, error) {
	trimmed := strings.Trim(host, "[]")
	if ip := net.ParseIP(trimmed); ip != nil {
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, trimmed)
	if err != nil {
		return nil, fmt.Errorf("resolve destination host: %w", err)
	}
	ips := make([]net.IP, 0, len(addrs))
	seen := make(map[string]struct{}, len(addrs))
	for _, addr := range addrs {
		if addr.IP == nil {
			continue
		}
		key := addr.IP.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		ips = append(ips, addr.IP)
	}
	return ips, nil
}

// HardenClient applies the SSRF egress policy to an HTTP client: redirects are
// not followed and the default transport resolves/validates destinations
// through DialContext. Custom non-*http.Transport round trippers are left
// untouched; callers are still expected to run ValidateURL before requests.
func HardenClient(client *http.Client) *http.Client {
	if client == nil {
		client = &http.Client{}
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	var transport *http.Transport
	switch existing := client.Transport.(type) {
	case nil:
		if base, ok := http.DefaultTransport.(*http.Transport); ok {
			transport = base.Clone()
		} else {
			transport = &http.Transport{}
		}
	case *http.Transport:
		transport = existing.Clone()
	default:
		return client
	}
	transport.Proxy = nil
	transport.DialContext = DialContext(nil)
	client.Transport = transport
	return client
}
