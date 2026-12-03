package main

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
)

const (
	releaseAPI = "https://api.github.com/repos/hanxi/pdf-workbench/releases/"
	devTag     = "dev"
)

// The packaging commands set these at link time. Local builds use the development channel.
var buildChannel, buildRevision, buildTime string

type releaseBuild struct {
	version  string
	revision string
	builtAt  string
	stable   bool
}

func (b releaseBuild) endpoint() string {
	if b.stable {
		return releaseAPI + "latest"
	}
	return releaseAPI + "tags/" + devTag
}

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
	state    updateState
	tag      string
	revision string
}

func (r updateResult) text(cx *core.Scope, build releaseBuild) string {
	switch r.state {
	case updateChecking:
		return locales.CheckingUpdates(cx)
	case updateCurrent:
		if build.stable {
			return locales.UpToDate(cx)
		}
		return locales.UpToDateDevelopment(cx)
	case updateAvailable:
		if build.stable {
			return locales.LatestStable(cx, r.tag)
		}
		return locales.LatestDevelopment(cx, shortRevision(r.revision))
	case updateNoRelease:
		if build.stable {
			return locales.NoStableRelease(cx)
		}
		return locales.NoDevelopmentRelease(cx)
	case updateFailed:
		return locales.UpdateCheckFailed(cx)
	default:
		return ""
	}
}

func updateResponse(status int, body io.Reader, build releaseBuild) updateResult {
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
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&release); err != nil || release.Draft {
		return failed
	}
	if !build.stable {
		// The release workflow records the SHA in the notes after uploading the packages.
		notes, ok := strings.CutPrefix(release.Body, "Development build from ")
		revision, _, _ := strings.Cut(notes, ".")
		if release.Tag != devTag || !release.Prerelease || !ok || len(revision) != 40 {
			return failed
		}
		if _, err := hex.DecodeString(revision); err != nil {
			return failed
		}
		if strings.EqualFold(build.revision, revision) {
			return updateResult{state: updateCurrent}
		}
		return updateResult{state: updateAvailable, tag: devTag, revision: revision}
	}
	version, tagged := strings.CutPrefix(release.Tag, "v")
	value, valid := stableVersion(version)
	if release.Prerelease || !tagged || !valid {
		return failed
	}
	if current, known := stableVersion(build.version); known && slices.Compare(current[:], value[:]) >= 0 {
		return updateResult{state: updateCurrent}
	}
	return updateResult{state: updateAvailable, tag: release.Tag}
}

func shortRevision(revision string) string {
	return revision[:min(len(revision), 7)]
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
