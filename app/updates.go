package main

import (
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
)

const latestReleaseURL = "https://api.github.com/repos/hanxi/pdf-workbench/releases/latest"

type updateState uint8

const (
	updateUnchecked updateState = iota
	updateChecking
	updateCurrent
	updateAvailable
	updateNoRelease
	updateFailed
)

type updateResult struct {
	state updateState
	tag   string
}

func (r updateResult) text(cx *core.Scope) string {
	switch r.state {
	case updateChecking:
		return locales.CheckingUpdates(cx)
	case updateCurrent:
		return locales.UpToDate(cx)
	case updateAvailable:
		return locales.LatestStable(cx, r.tag)
	case updateNoRelease:
		return locales.NoStableRelease(cx)
	case updateFailed:
		return locales.UpdateCheckFailed(cx)
	default:
		return ""
	}
}

func updateResponse(status int, body io.Reader, version string) updateResult {
	failed := updateResult{state: updateFailed}
	switch status {
	case 404:
		return updateResult{state: updateNoRelease}
	case 200:
	default:
		return failed
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&release); err != nil || release.Draft || release.Prerelease {
		return failed
	}
	value, valid := stableVersion(strings.TrimPrefix(release.Tag, "v"))
	if !valid || !strings.HasPrefix(release.Tag, "v") {
		return failed
	}
	if current, known := stableVersion(version); known && slices.Compare(current[:], value[:]) >= 0 {
		return updateResult{state: updateCurrent}
	}
	return updateResult{state: updateAvailable, tag: release.Tag}
}

func stableVersion(text string) ([3]uint64, bool) {
	var version [3]uint64
	parts := strings.Split(text, ".")
	if len(parts) != len(version) {
		return version, false
	}
	for i, part := range parts {
		value, err := strconv.ParseUint(part, 10, 64)
		if err != nil || strconv.FormatUint(value, 10) != part {
			return version, false
		}
		version[i] = value
	}
	return version, true
}
