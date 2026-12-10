package audio

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var restrictedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:10::/28"),
	netip.MustParsePrefix("2001:20::/28"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip == netip.MustParseAddr("192.0.0.9") || ip == netip.MustParseAddr("192.0.0.10") {
		return true
	}
	for _, prefix := range restrictedNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func validateAudioURL(u *url.URL) error {
	if u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return fmt.Errorf("audio source must use an HTTPS URL without credentials")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return fmt.Errorf("audio source must use a public address")
	}
	if ip, err := netip.ParseAddr(host); err == nil && !publicIP(ip) {
		return fmt.Errorf("audio source must use a public address")
	}
	return nil
}

type ipLookup func(context.Context, string, string) ([]netip.Addr, error)

func publicAddresses(ctx context.Context, host string, lookup ipLookup) ([]netip.Addr, error) {
	ips, err := lookup(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve audio destination: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("audio destination has no addresses")
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return nil, fmt.Errorf("audio destination resolves to a non-public address")
		}
	}
	return ips, nil
}

func dialPublic(ctx context.Context, network, address string, lookup ipLookup, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := publicAddresses(ctx, host, lookup)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		conn, e := dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return conn, nil
		}
		err = e
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, err
}

var defaultAudioTransport = func() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return dialPublic(ctx, network, address, net.DefaultResolver.LookupNetIP, dialer.DialContext)
	}
	tr.ResponseHeaderTimeout = 30 * time.Second
	tr.TLSHandshakeTimeout = 10 * time.Second
	return tr
}()

var defaultAudioClient = &http.Client{Transport: defaultAudioTransport, Timeout: 30 * time.Minute}

type audioTransport struct{ base http.RoundTripper }

func (t audioTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := validateAudioURL(r.URL); err != nil {
		return nil, err
	}
	// Custom transports and proxies remain trusted: they may route or resolve independently.
	if _, err := publicAddresses(r.Context(), r.URL.Hostname(), net.DefaultResolver.LookupNetIP); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(r)
}
