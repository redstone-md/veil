package update

import (
	"context"
	"strings"
)

// IsNewer is a deliberately conservative version comparison: it reports
// whether latestTag differs from currentVersion, treating a "dev" or empty
// current version as older than any release. Release tags are linear
// "vX.Y.Z", so a difference means a newer release.
func IsNewer(latestTag, currentVersion string) bool {
	latest := strings.TrimPrefix(latestTag, "v")
	current := strings.TrimPrefix(currentVersion, "v")
	if current == "dev" || current == "" {
		return latest != ""
	}
	return latest != current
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
