package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebSocketUpgradeRequiresMatchingLocalOrigin(t *testing.T) {
	checkOrigin := newWorkbenchRuntime().upgrader.CheckOrigin
	cases := []struct {
		name        string
		requestURL  string
		origin      string
		authorization string
		want        bool
	}{
		{name: "same origin", requestURL: "http://127.0.0.1:8787/v1/terminal", origin: "http://127.0.0.1:8787", want: true},
		{name: "different local port", requestURL: "http://127.0.0.1:8787/v1/terminal", origin: "http://127.0.0.1:3000", want: false},
		{name: "different loopback hostname", requestURL: "http://127.0.0.1:8787/v1/terminal", origin: "http://localhost:8787", want: false},
		{name: "foreign origin", requestURL: "http://127.0.0.1:8787/v1/terminal", origin: "https://attacker.example", want: false},
		{name: "missing browser origin", requestURL: "http://127.0.0.1:8787/v1/terminal", want: false},
		{name: "token-authenticated non-browser client", requestURL: "http://127.0.0.1:8787/v1/terminal", authorization: "Bearer configured-token", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tc.requestURL, nil)
			if tc.origin != "" { request.Header.Set("Origin", tc.origin) }
			if tc.authorization != "" { request.Header.Set("Authorization", tc.authorization) }
			if got := checkOrigin(request); got != tc.want {
				t.Fatalf("CheckOrigin() = %v, want %v", got, tc.want)
			}
		})
	}
}
