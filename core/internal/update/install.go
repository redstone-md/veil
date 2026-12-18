package update

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/mod/semver"
)

// IsNewer reports whether latestTag is a later release than
// currentVersion by semantic versioning, so an older release is never
// newer and a pre-release precedes its release. The leading "v" is
// optional. It fails when either is no semantic version: a development
// build ("dev") cannot tell which release is newer, and installs one only
// when forced.
func IsNewer(latestTag, currentVersion string) (bool, error) {
	latest, current := canonicalVersion(latestTag), canonicalVersion(currentVersion)
	if !semver.IsValid(current) {
		return false, fmt.Errorf("update: the running build %q is not a release", currentVersion)
	}
	if !semver.IsValid(latest) {
		return false, fmt.Errorf("update: the latest release %q has no semantic version", latestTag)
	}
	return semver.Compare(latest, current) > 0, nil
}

// canonicalVersion is v with the leading "v" semver requires.
func canonicalVersion(v string) string {
	return "v" + strings.TrimPrefix(v, "v")
}

// Install downloads r's asset for the running platform, checks it against
// the release's checksums.txt and every extra verifier, and installs it at
// target with Replace. It returns ErrPendingRestart once the new binary is
// in place.
func (c *Client) Install(ctx context.Context, r *Release, target string, extra ...Verifier) error {
	asset, err := AssetForPlatform(r)
	if err != nil {
		return err
	}
	blob, err := c.Download(ctx, asset)
	if err != nil {
		return err
	}
	expected, err := c.FetchChecksum(ctx, r, asset.Name)
	if err != nil {
		return err
	}
	verifiers := append([]Verifier{ChecksumVerifier{ExpectedHex: expected}}, extra...)
	return Replace(target, blob, verifiers...)
}
