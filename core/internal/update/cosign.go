// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

// CosignVerifier checks that a downloaded blob was signed via the
// Sigstore (cosign keyless) flow, by an identity that matches the
// expected GitHub Actions release workflow.
//
// Wire shape: the GitHub release MUST publish a Sigstore bundle
// alongside the binary, named `<asset>.sigstore`, as written by
// `cosign sign-blob ... --bundle`, in the protobuf bundle format or
// cosign's legacy one. The verifier loads the bundle, fetches Sigstore's
// trusted root via TUF (cached on disk, in TUFCachePath), and asserts:
//
//   - the bundle's cryptographic chain validates,
//   - the certificate's SAN matches Subject (e.g. the release
//     workflow's GitHub URI),
//   - the OIDC issuer matches Issuer (typically GitHub Actions),
//   - the supplied artifact bytes match the bundle's signature.
//
// If any check fails the binary is NOT installed.
type CosignVerifier struct {
	// BundleJSON is the raw bytes of the `*.sigstore` file
	// produced by cosign sign-blob --bundle, in either format.
	BundleJSON []byte

	// Subject is the expected SAN URI inside the leaf certificate.
	// For a GitHub Actions release workflow that path is
	// `https://github.com/<owner>/<repo>/.github/workflows/<file>@refs/tags/<tag>`.
	Subject string

	// Issuer is the expected OIDC issuer; for GitHub Actions this
	// is `https://token.actions.githubusercontent.com`.
	Issuer string

	// TrustedRootPath, when non-empty, loads a TrustedRoot JSON
	// file from disk instead of fetching one over the network.
	// Useful for air-gapped operators and for tests.
	TrustedRootPath string

	// TUFCachePath is the directory the trusted root fetched over TUF is
	// cached in; empty means $HOME/.sigstore/root. It must be writable.
	TUFCachePath string
}

// Verify satisfies the Verifier interface.
func (v CosignVerifier) Verify(blob []byte) error {
	if len(v.BundleJSON) == 0 {
		return errors.New("update/cosign: BundleJSON is empty")
	}
	if v.Subject == "" || v.Issuer == "" {
		return errors.New("update/cosign: Subject and Issuer are required")
	}

	b, err := parseBundle(v.BundleJSON, blob)
	if err != nil {
		return fmt.Errorf("update/cosign: bundle parse: %w", err)
	}

	trusted, err := v.loadTrustedRoot()
	if err != nil {
		return err
	}

	verifier, err := verify.NewVerifier(trusted,
		verify.WithSignedCertificateTimestamps(1),
		verify.WithTransparencyLog(1),
		verify.WithObserverTimestamps(1),
	)
	if err != nil {
		return fmt.Errorf("update/cosign: build verifier: %w", err)
	}

	identity, err := verify.NewShortCertificateIdentity(v.Issuer, "", v.Subject, "")
	if err != nil {
		return fmt.Errorf("update/cosign: identity: %w", err)
	}

	policy := verify.NewPolicy(
		verify.WithArtifact(bytes.NewReader(blob)),
		verify.WithCertificateIdentity(identity),
	)

	if _, err := verifier.Verify(b, policy); err != nil {
		return fmt.Errorf("update/cosign: verify: %w", err)
	}
	return nil
}

func (v CosignVerifier) loadTrustedRoot() (root.TrustedMaterial, error) {
	if v.TrustedRootPath != "" {
		raw, err := os.ReadFile(v.TrustedRootPath)
		if err != nil {
			return nil, fmt.Errorf("update/cosign: read trusted root: %w", err)
		}
		tr, err := root.NewTrustedRootFromJSON(raw)
		if err != nil {
			return nil, fmt.Errorf("update/cosign: parse trusted root: %w", err)
		}
		return tr, nil
	}
	// One TUF fetch from the Sigstore public-good instance, refreshing the
	// cache it keeps (a live trusted root would keep refreshing in the
	// background after the update is done).
	opts := v.tufOptions()
	tr, err := root.FetchTrustedRootWithOptions(opts)
	if err != nil {
		return nil, fmt.Errorf("update/cosign: fetch Sigstore's trusted root from %s, cached in %s: %w; "+
			"this needs HTTPS access to that host and write access to the cache directory",
			opts.RepositoryBaseURL, opts.CachePath, err)
	}
	return tr, nil
}

// tufOptions are those of the TUF client that fetches Sigstore's trusted
// root: the public-good instance, cached in TUFCachePath when it is set.
func (v CosignVerifier) tufOptions() *tuf.Options {
	opts := tuf.DefaultOptions()
	if v.TUFCachePath != "" {
		opts.CachePath = v.TUFCachePath
	}
	return opts
}

// GitHubActionsIssuer is the OIDC issuer of the certificates GitHub
// Actions workflows sign with.
const GitHubActionsIssuer = "https://token.actions.githubusercontent.com"

// ReleaseSubject is the certificate identity of repo's release workflow
// run for tag, the signer of that release's assets.
func ReleaseSubject(repo, tag string) string {
	return fmt.Sprintf("https://github.com/%s/.github/workflows/release.yml@refs/tags/%s", repo, tag)
}

// Signature fetches the Sigstore bundle published beside asset,
// "<asset>.sigstore", and returns the verifier that checks the asset was
// signed by c.Repo's release workflow for r's tag, against Sigstore's
// trusted root fetched over TUF and cached in c.SigstoreCache.
func (c *Client) Signature(ctx context.Context, r *Release, asset *Asset) (CosignVerifier, error) {
	name := asset.Name + ".sigstore"
	for i := range r.Assets {
		if r.Assets[i].Name == name {
			b, err := c.Download(ctx, &r.Assets[i])
			if err != nil {
				return CosignVerifier{}, err
			}
			return CosignVerifier{
				BundleJSON: b, Subject: ReleaseSubject(c.Repo, r.TagName), Issuer: GitHubActionsIssuer,
				TUFCachePath: c.SigstoreCache,
			}, nil
		}
	}
	return CosignVerifier{}, fmt.Errorf("update: release %s has no %s signature", r.TagName, name)
}
