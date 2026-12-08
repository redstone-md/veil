// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package connect wires the `veil connect` subcommand to the
// embeddable client in internal/client.
package connect

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// Command returns the `veil connect` cli.Command.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "connect",
		Usage: "Connect to a Veil server and expose a local SOCKS5 proxy",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "config",
				Aliases: []string{"c"},
				Usage:   "Path to the client YAML configuration file",
			},
			&cli.StringFlag{
				Name:    "link",
				Aliases: []string{"l"},
				Usage:   "veil:// share link (alternative to --config)",
			},
			&cli.DurationFlag{
				Name:  "stats",
				Usage: "Log a one-line status summary (throughput, RTT, cipher, streams) at this interval, e.g. 10s; 0 disables",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			cfgPath := cmd.String("config")
			link := cmd.String("link")
			if cfgPath == "" && link == "" {
				return errors.New("connect: --config or --link is required")
			}
			if cfgPath != "" && link != "" {
				return errors.New("connect: --config and --link are mutually exclusive")
			}
			return run(ctx, cfgPath, link, cmd.Duration("stats"))
		},
	}
}

func run(ctx context.Context, cfgPath, link string, statsEvery time.Duration) error {
	var cfg *config.ClientConfig
	switch {
	case cfgPath != "":
		c, err := config.LoadClient(cfgPath)
		if err != nil {
			return err
		}
		cfg = c
	case link != "":
		c, err := sharelink.Decode(link)
		if err != nil {
			return fmt.Errorf("decode link: %w", err)
		}
		// A link never names a key file; without an inline key the
		// client's key lives in the working directory.
		c.StaticKeyPath = "veil-client.key"
		if err := c.Validate(); err != nil {
			return err
		}
		cfg = c
	}

	logger := slog.Default()
	cli := client.New(cfg, logger, client.ListenerFunc(func(e client.Event) {
		// Traffic ticks fire every second; they feed GUIs, not logs
		// (use --stats for a periodic summary instead).
		if e.Type == client.EventTraffic {
			return
		}
		// At the CLI level events surface as info-level slog
		// records; the structured fields make them grep-friendly.
		// A profile update's message is a link holding the user's
		// key, which logs never carry.
		msg := e.Message
		if e.Type == client.EventProfileUpdate {
			msg = ""
		}
		logger.Info("event", "type", e.Type, "msg", msg,
			"transport", e.Transport, "remote", e.Remote)
	}))
	id, err := deviceID(filepath.Join(filepath.Dir(cfg.StaticKeyPath), deviceFile))
	if err != nil {
		logger.Warn("device ID kept for this run only", "err", err)
	}
	cli.SetDevice(id, deviceName())
	if statsEvery > 0 {
		go logStats(ctx, cli, logger, statsEvery)
	}
	if err := cli.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "veil:", err)
		return err
	}
	return nil
}

// logStats prints a compact status line every interval.
func logStats(ctx context.Context, c *client.Client, logger *slog.Logger, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m := c.Snapshot()
		if !m.Connected {
			logger.Info("stats", "connected", false, "reconnects", m.Reconnects)
			continue
		}
		logger.Info("stats",
			"transport", m.Transport,
			"cipher", m.Cipher,
			"rtt_ms", m.RTTMillis,
			"streams", m.Streams,
			"down_mbps", float64(m.RateRx)*8/1e6,
			"up_mbps", float64(m.RateTx)*8/1e6,
			"rx_total", m.BytesRx,
			"tx_total", m.BytesTx,
			"uptime_s", m.UptimeSecs,
			"reconnects", m.Reconnects,
		)
	}
}
