package noinsecuretlsorcors

import (
	"crypto/tls"
	"net/http"
)

func BadTLS() (*tls.Config, *tls.Config) {
	c1 := &tls.Config{
		InsecureSkipVerify: true, // want `tls\.Config\{InsecureSkipVerify: true\} disables certificate verification`
	}
	c2 := &tls.Config{
		MinVersion: tls.VersionTLS10, // want `tls\.VersionTLS10 is deprecated and insecure`
	}
	return c1, c2
}

func GoodTLS() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
	}
}

func BadCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Credentials", "true") // want `combining Access-Control-Allow-Origin: \* with Access-Control-Allow-Credentials: true`
}

func GoodCORS(w http.ResponseWriter, origin string) {
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
}
