package agent

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsPublicNetworkIPRejectsPrivateAndReservedAddresses(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{"1.1.1.1", true},
		{"2606:4700:4700::1111", true},
		{"10.0.0.1", false},
		{"172.16.0.1", false},
		{"192.168.1.1", false},
		{"100.64.0.1", false},
		{"192.0.2.1", false},
		{"198.18.0.1", false},
		{"203.0.113.1", false},
		{"127.0.0.1", false},
		{"169.254.1.1", false},
		{"224.0.0.1", false},
		{"::1", false},
		{"fc00::1", false},
		{"fe80::1", false},
		{"2001:db8::1", false},
		{"64:ff9b::a00:1", false},
		{"::ffff:127.0.0.1", false},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			if got := isPublicNetworkIP(net.ParseIP(tc.value)); got != tc.want {
				t.Fatalf("isPublicNetworkIP(%s) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func TestRestrictedHTTPTransportBlocksDNSRebindingToLoopback(t *testing.T) {
	transport := restrictedHTTPTransportWithLookup(false, func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("127.0.0.1")}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := transport.DialContext(ctx, "tcp", "allowed.example:443")
	if err == nil {
		t.Fatal("mixed public/private DNS answers were allowed")
	}
}

func TestRestrictedHTTPTransportAllowsOnlyLoopbackForLocalTargets(t *testing.T) {
	lookup := func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}, nil
	}
	if err := validateResolvedHTTPAddresses([]net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}, true); err != nil {
		t.Fatalf("loopback DNS answers were rejected: %v", err)
	}
	if err := validateResolvedHTTPAddresses([]net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("10.0.0.1")}, true); err == nil {
		t.Fatal("mixed loopback and private non-loopback answers were allowed")
	}
	transport := restrictedHTTPTransportWithLookup(true, lookup)
	if transport == nil {
		t.Fatal("local restricted transport was not created")
	}
}

func TestHTTPToolCanReachLoopbackServerThroughRestrictedTransport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("local-ok"))
	}))
	defer server.Close()
	runtime := ToolRuntime{}
	result, err := runtime.httpRequest(context.Background(), map[string]any{"method": "GET", "url": server.URL})
	if err != nil {
		t.Fatal(err)
	}
	response, ok := result.(map[string]any)
	if !ok || response["body"] != "local-ok" {
		t.Fatalf("unexpected HTTP tool response: %#v", result)
	}
}

func TestHTTPToolDoesNotFollowLocalRedirectToRemoteHost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/", http.StatusFound)
	}))
	defer server.Close()
	runtime := ToolRuntime{}
	_, err := runtime.httpRequest(context.Background(), map[string]any{"method": "GET", "url": server.URL})
	if err == nil || !errors.Is(err, errors.Unwrap(err)) && err.Error() == "" {
		t.Fatalf("remote redirect was not rejected: %v", err)
	}
}
