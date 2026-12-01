package colortheme

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"
)

func remoteFixtureOptions(base string, client *http.Client) *FetchOptions {
	return &FetchOptions{Client: client, OpenVSXBase: base + "/open", MarketplaceBase: base + "/market"}
}

type remoteTestRoundTripper func(*http.Request) (*http.Response, error)

func (fn remoteTestRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func remoteTestServer(t *testing.T, handler http.HandlerFunc) (string, *http.Client) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	var server *httptest.Server
	switch {
	case err == nil:
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		server = httptest.NewServer(handler)
		t.Cleanup(server.Close)
	case errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES):
		t.Logf("loopback bind unavailable, using httptest in-memory networking: %v", err)
		server = httptest.NewTestServer(t, handler)
	default:
		t.Fatal(err)
	}
	client := *server.Client()
	base, transport := server.URL, client.Transport
	client.Transport = remoteTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme+"://"+r.URL.Host != base {
			return nil, fmt.Errorf("test HTTP client refused non-fixture URL %q", r.URL)
		}
		return transport.RoundTrip(r)
	})
	return base, &client
}
