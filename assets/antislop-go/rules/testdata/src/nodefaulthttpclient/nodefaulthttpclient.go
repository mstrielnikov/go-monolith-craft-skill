package nodefaulthttpclient

import (
	"net/http"
	"time"
)

func BadClients(req *http.Request) {
	_, _ = http.Get("https://example.com")           // want `do not call package-level http\.Get`
	_, _ = http.Post("https://example.com", "", nil) // want `do not call package-level http\.Post`
	_, _ = http.DefaultClient.Do(req)                // want `do not use http\.DefaultClient`
	_, _ = http.DefaultTransport.RoundTrip(req)      // want `do not use http\.DefaultTransport directly`
}

func GoodClient() *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConnsPerHost = 64
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: base,
	}
}

func GoodHeaderGet(h http.Header) string {
	return h.Get("X-Request-ID")
}
