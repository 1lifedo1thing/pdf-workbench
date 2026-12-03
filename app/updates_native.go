//go:build !js

package main

import (
	"context"
	"net/http"
	"time"
)

func checkForUpdate(ctx context.Context, endpoint string, build releaseBuild) updateResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return updateResult{state: updateFailed}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return updateResult{state: updateFailed}
	}
	defer resp.Body.Close()
	return updateResponse(resp.StatusCode, resp.Body, build)
}
