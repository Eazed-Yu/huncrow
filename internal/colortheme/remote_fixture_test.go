package colortheme

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func remoteFixtureOptions(base string, client *http.Client) *FetchOptions {
	return &FetchOptions{Client: client, OpenVSXBase: base + "/open", MarketplaceBase: base + "/market"}
}

type remoteTestRoundTripper func(*http.Request) (*http.Response, error)

func (fn remoteTestRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func remoteTestServer(t *testing.T, handler http.HandlerFunc) (string, *http.Client) {
	t.Helper()
	server := httptest.NewTestServer(t, handler)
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
