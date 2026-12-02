package lspinstall

import (
	"net/http"
	"testing"
)

func TestHTTPClientProxyUsesSuppliedEnv(t *testing.T) {
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(key, "http://process-proxy.test:8080")
	}
	t.Setenv("NO_PROXY", "*")
	env := []string{
		"http_proxy=http://http-proxy.test:8080",
		"HTTPS_PROXY=http://https-proxy.test:8080",
		"no_proxy=internal.test,10.0.0.0/8",
	}
	for _, tc := range []struct {
		url, want string
	}{
		{"http://example.test/a", "http://http-proxy.test:8080"},
		{"https://example.test/a", "http://https-proxy.test:8080"},
		{"https://a.internal.test", ""},
		{"http://10.0.2.3", ""},
		{"http://localhost:8080", ""},
	} {
		t.Run(tc.url, func(t *testing.T) {
			checkRequestProxy(t, env, tc.url, tc.want)
		})
	}
	checkRequestProxy(t, nil, "https://example.test/a", "")
}

func checkRequestProxy(t *testing.T, env []string, target, want string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := newHTTPClient(env).Transport.(*http.Transport).Proxy(req)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if result != nil {
		got = result.String()
	}
	if got != want {
		t.Errorf("proxy for %s = %q, want %q", target, got, want)
	}
}
