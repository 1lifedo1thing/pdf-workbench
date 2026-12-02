//go:build !js

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckForUpdate(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   updateResult
	}{
		{"newer", 200, `{"tag_name":"v0.10.0"}`, updateResult{state: updateAvailable, tag: "v0.10.0"}},
		{"current", 200, `{"tag_name":"v0.9.0"}`, updateResult{state: updateCurrent}},
		{"older", 200, `{"tag_name":"v0.8.0"}`, updateResult{state: updateCurrent}},
		{"no stable release", 404, "", updateResult{state: updateNoRelease}},
		{"rate limited", 429, "", updateResult{state: updateFailed}},
		{"invalid tag", 200, `{"tag_name":"dev"}`, updateResult{state: updateFailed}},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			if got := checkForUpdate(t.Context(), server.URL, "0.9.0"); got != test.want {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
		})
	}
}
