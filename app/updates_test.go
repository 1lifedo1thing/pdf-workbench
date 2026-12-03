//go:build !js

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
			if got := checkForUpdate(t.Context(), server.URL, releaseBuild{version: "0.9.0", stable: true}); got != test.want {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestDevelopmentUpdate(t *testing.T) {
	const revision = "a3680dc4eee8ac8df5e52076871ac905e1ed6934"
	const release = `{"tag_name":"dev","prerelease":true,"body":"Development build from ` + revision + `. Run: https://example.com/run"}`
	available := updateResult{state: updateAvailable, tag: "dev", revision: revision}
	for _, test := range []struct {
		name     string
		revision string
		status   int
		body     string
		want     updateResult
	}{
		{"current", revision, 200, release, updateResult{state: updateCurrent}},
		{"different build", strings.Repeat("a", 40), 200, release, available},
		{"local build", "", 200, release, available},
		{"no dev release", revision, 404, "", updateResult{state: updateNoRelease}},
		{"stable release", revision, 200, `{"tag_name":"v0.1.0"}`, updateResult{state: updateFailed}},
		{"missing source revision", revision, 200, `{"tag_name":"dev","prerelease":true}`, updateResult{state: updateFailed}},
		{"malformed source revision", revision, 200, strings.Replace(release, revision, strings.Repeat("z", 40), 1), updateResult{state: updateFailed}},
	} {
		t.Run(test.name, func(t *testing.T) {
			build := releaseBuild{version: "0.1.0", revision: test.revision}
			if got := updateResponse(test.status, strings.NewReader(test.body), build); got != test.want {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestUpdateEndpoint(t *testing.T) {
	if got := (releaseBuild{}).endpoint(); got != releaseAPI+"tags/dev" {
		t.Errorf("dev endpoint = %q", got)
	}
	if got := (releaseBuild{stable: true}).endpoint(); got != releaseAPI+"latest" {
		t.Errorf("stable endpoint = %q", got)
	}
}
