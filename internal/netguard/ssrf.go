package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrInvalidURL       = errors.New("invalid URL")
	ErrForbiddenHost    = errors.New("forbidden host or IP address")
	ErrTooManyRedirects = errors.New("too many redirects")
)

func IsForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() ||
		ip.IsMulticast()
}

func ValidateURL(rawURL string, allowPrivateIPs bool) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty URL", ErrInvalidURL)
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: unsupported scheme %q", ErrInvalidURL, u.Scheme)
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%w: missing host", ErrInvalidURL)
	}

	if !allowPrivateIPs {
		if isLocalHostname(host) {
			return nil, fmt.Errorf("%w: %q", ErrForbiddenHost, host)
		}
		if ip := net.ParseIP(host); ip != nil && IsForbiddenIP(ip) {
			return nil, fmt.Errorf("%w: %s", ErrForbiddenHost, ip.String())
		}
	}

	return u, nil
}

func isLocalHostname(host string) bool {
	return host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local")
}

func NewSafeTransport(allowPrivateIPs bool, dialTimeout time.Duration) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
	}

	return &http.Transport{
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        100,
		IdleConnTimeout:     60 * time.Second,
		ForceAttemptHTTP2:   true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
			}

			if !allowPrivateIPs && isLocalHostname(strings.ToLower(host)) {
				return nil, fmt.Errorf("%w: %q", ErrForbiddenHost, host)
			}

			ipAddrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ipAddrs) == 0 {
				return nil, fmt.Errorf("%w: no IP addresses resolved for %q", ErrInvalidURL, host)
			}

			if !allowPrivateIPs {
				for _, ipAddr := range ipAddrs {
					if IsForbiddenIP(ipAddr.IP) {
						return nil, fmt.Errorf("%w: %s", ErrForbiddenHost, ipAddr.IP.String())
					}
				}
			}

			var lastErr error
			for _, ipAddr := range ipAddrs {
				target := net.JoinHostPort(ipAddr.IP.String(), port)
				conn, dialErr := dialer.DialContext(ctx, network, target)
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
	}
}

func NewRedirectPolicy(maxRedirects int, allowPrivateIPs bool) func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("%w: limit %d exceeded", ErrTooManyRedirects, maxRedirects)
		}
		if _, err := ValidateURL(req.URL.String(), allowPrivateIPs); err != nil {
			return err
		}
		return nil
	}
}
