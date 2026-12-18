// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package update wires the `veil update` CLI subcommand: query the
// release channel, optionally download the platform asset, verify
// its checksum, and atomically replace the running binary.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	upd "github.com/redstone-md/veil/core/internal/update"
)

// Command returns the `veil update` cli.Command tree.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "update",
		Usage: "Check for and install Veil updates",
		Commands: []*cli.Command{
			checkCmd(),
			applyCmd(),
		},
	}
}

func repoFlag() cli.Flag {
	return &cli.StringFlag{
		Name:  "repo",
		Usage: "GitHub repository (owner/name) to consult",
		Value: upd.DefaultRepo,
	}
}

func checkCmd() *cli.Command {
	return &cli.Command{
		Name:  "check",
		Usage: "Print the latest available release without installing",
		Flags: []cli.Flag{
			repoFlag(),
			&cli.BoolFlag{
				Name:  "json",
				Usage: "Emit a single JSON object suitable for machine consumption (used by the desktop GUI)",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			c := upd.New(cmd.String("repo"))
			r, err := c.Latest(ctx)
			if err != nil {
				return err
			}
			newer, cmpErr := upd.IsNewer(r.TagName, buildinfo.Version)
			if cmd.Bool("json") {
				// A build that cannot be compared has no update to offer.
				out := struct {
					Current         string `json:"current"`
					Latest          string `json:"latest"`
					UpdateAvailable bool   `json:"update_available"`
					URL             string `json:"url"`
					PublishedAt     string `json:"published_at"`
				}{
					Current:         buildinfo.Version,
					Latest:          r.TagName,
					UpdateAvailable: newer,
					URL:             r.HTMLURL,
					PublishedAt:     r.PublishedAt.UTC().Format("2006-01-02"),
				}
				return json.NewEncoder(os.Stdout).Encode(out)
			}
			fmt.Printf("Latest release : %s\n", r.TagName)
			fmt.Printf("Published      : %s\n", r.PublishedAt.UTC().Format("2006-01-02"))
			fmt.Printf("URL            : %s\n", r.HTMLURL)
			fmt.Printf("Running version: %s\n", buildinfo.Version)
			switch {
			case cmpErr != nil:
				fmt.Printf("\n%v.\n", cmpErr)
			case newer:
				fmt.Println("\nA newer release is available. Run `veil update apply` to install.")
			default:
				fmt.Println("\nUp to date.")
			}
			fmt.Println()
			fmt.Println("Available assets:")
			for _, a := range r.Assets {
				fmt.Printf("  %-32s  %d bytes\n", a.Name, a.Size)
			}
			return nil
		},
	}
}

func applyCmd() *cli.Command {
	return &cli.Command{
		Name:  "apply",
		Usage: "Download, verify, and install the latest release",
		Flags: []cli.Flag{
			repoFlag(),
			&cli.BoolFlag{
				Name:  "force",
				Usage: "Install the latest release even when it is not newer than the running version, or the running build is not a release",
			},
			&cli.StringFlag{
				Name:  "target",
				Usage: "Path of the binary to replace (defaults to the running executable)",
			},
			&cli.BoolFlag{
				Name:  "cosign",
				Usage: "Require a valid Sigstore (cosign keyless) signature on the asset",
			},
			&cli.StringFlag{
				Name:  "cosign-subject",
				Usage: "Expected Subject (SAN URI) inside the signing certificate; defaults to the project release workflow",
			},
			&cli.StringFlag{
				Name:  "cosign-issuer",
				Usage: "Expected OIDC issuer for the signing certificate",
				Value: upd.GitHubActionsIssuer,
			},
			&cli.StringFlag{
				Name:  "cosign-trusted-root",
				Usage: "Path to a Sigstore TrustedRoot JSON (offline mode)",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			c := upd.New(cmd.String("repo"))
			r, err := c.Latest(ctx)
			if err != nil {
				return err
			}
			if !cmd.Bool("force") {
				newer, err := upd.IsNewer(r.TagName, buildinfo.Version)
				if err != nil {
					return fmt.Errorf("%w; pass --force to install %s", err, r.TagName)
				}
				if !newer {
					fmt.Printf("Already on %s, no older than %s; pass --force to install it.\n", buildinfo.Version, r.TagName)
					return nil
				}
			}
			asset, err := upd.AssetForPlatform(r)
			if err != nil {
				return err
			}
			var extra []upd.Verifier
			if cmd.Bool("cosign") {
				sig, err := signature(ctx, cmd, c, r, asset)
				if err != nil {
					return fmt.Errorf("cosign: %w", err)
				}
				extra = append(extra, sig)
			}
			fmt.Printf("Downloading %s (%d bytes) and verifying its SHA-256…\n", asset.Name, asset.Size)

			target := cmd.String("target")
			if target == "" {
				exe, err := os.Executable()
				if err != nil {
					return fmt.Errorf("update: locate self: %w", err)
				}
				target = exe
			}
			err = c.Install(ctx, r, target, extra...)
			switch {
			case err == nil:
				fmt.Println("Installed.")
				return nil
			case errors.Is(err, upd.ErrPendingRestart):
				fmt.Printf("Installed at %s. Restart required.\n", target)
				if runtime.GOOS == "windows" {
					fmt.Printf("(Windows: previous binary saved as %s.old)\n", target)
				}
				return nil
			default:
				return err
			}
		},
	}
}

// signature is the verifier of asset's Sigstore signature, with the
// identity and trusted root apply's --cosign-* flags set.
func signature(ctx context.Context, cmd *cli.Command, c *upd.Client, r *upd.Release, asset *upd.Asset) (upd.CosignVerifier, error) {
	sig, err := c.Signature(ctx, r, asset)
	if err != nil {
		return sig, err
	}
	if subject := cmd.String("cosign-subject"); subject != "" {
		sig.Subject = subject
	}
	sig.Issuer = cmd.String("cosign-issuer")
	sig.TrustedRootPath = cmd.String("cosign-trusted-root")
	fmt.Printf("Verifying the Sigstore signature too (subject=%s)\n", sig.Subject)
	return sig, nil
}
