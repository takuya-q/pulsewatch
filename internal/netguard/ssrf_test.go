package netguard

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestValidateURL(t *testing.T) {
	cases := []struct {
		name            string
		rawURL          string
		allowPrivateIPs bool
		wantErr         error
	}{
		{name: "valid https", rawURL: "https://example.com/health", allowPrivateIPs: false},
		{name: "valid http", rawURL: "http://example.org:8080/ping", allowPrivateIPs: false},
		{name: "empty URL", rawURL: "   ", allowPrivateIPs: true, wantErr: ErrInvalidURL},
		{name: "unsupported ftp scheme", rawURL: "ftp://example.com/file", allowPrivateIPs: true, wantErr: ErrInvalidURL},
		{name: "unsupported file scheme", rawURL: "file:///etc/passwd", allowPrivateIPs: true, wantErr: ErrInvalidURL},
		{name: "missing host", rawURL: "https:///path", allowPrivateIPs: true, wantErr: ErrInvalidURL},
		{name: "block localhost", rawURL: "http://localhost:8080/api", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "block subdomain localhost", rawURL: "http://foo.localhost/api", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "block 127.0.0.1", rawURL: "http://127.0.0.1:8080", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "block IPv6 loopback", rawURL: "http://[::1]:8080", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "block 10.x private", rawURL: "http://10.0.0.1", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "block 172.16.x private", rawURL: "http://172.16.0.1", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "block 192.168.x private", rawURL: "http://192.168.1.1", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "block link-local metadata", rawURL: "http://169.254.169.254/latest/meta-data", allowPrivateIPs: false, wantErr: ErrForbiddenHost},
		{name: "allow loopback when enabled", rawURL: "http://127.0.0.1:8080", allowPrivateIPs: true},
		{name: "allow localhost when enabled", rawURL: "http://localhost:8080", allowPrivateIPs: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateURL(tc.rawURL, tc.allowPrivateIPs)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected error %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestNewRedirectPolicy(t *testing.T) {
	policy := NewRedirectPolicy(2, false)
	makeReq := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse url: %v", err)
		}
		return &http.Request{URL: u}
	}

	if err := policy(makeReq("https://example.com/ok"), []*http.Request{makeReq("https://example.com/1")}); err != nil {
		t.Fatalf("expected valid redirect to be allowed, got %v", err)
	}

	if err := policy(makeReq("https://example.com/3"), []*http.Request{makeReq("https://example.com/1"), makeReq("https://example.com/2")}); !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("expected ErrTooManyRedirects, got %v", err)
	}

	if err := policy(makeReq("http://127.0.0.1/secret"), []*http.Request{makeReq("https://example.com/1")}); !errors.Is(err, ErrForbiddenHost) {
		t.Fatalf("expected ErrForbiddenHost on redirect to loopback, got %v", err)
	}
}

func TestSafeTransport_RejectsLoopbackDial(t *testing.T) {
	tr := NewSafeTransport(false, time.Second)
	conn, err := tr.DialContext(context.Background(), "tcp", "127.0.0.1:80")
	if conn != nil {
		_ = conn.Close()
		t.Fatal("expected nil connection for loopback IP")
	}
	if !errors.Is(err, ErrForbiddenHost) {
		t.Fatalf("expected ErrForbiddenHost, got %v", err)
	}
}
