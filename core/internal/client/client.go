// Package client implements the embeddable Veil client: dial a
// configured server, run the Noise XK initiator handshake, expose a
// local SOCKS5 proxy, and (optionally) generate cover traffic.
//
// Both the `veil connect` CLI and the C-API (libveil) live on top
// of this package. Keeping the orchestration here means the two
// front ends cannot drift in behaviour.
package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/dpi/decoy"
	"github.com/redstone-md/veil/core/internal/dpi/mimicry"
	"github.com/redstone-md/veil/core/internal/dpi/snipool"
	"github.com/redstone-md/veil/core/internal/dpi/utlsdial"
	"github.com/redstone-md/veil/core/internal/outbound"
	"github.com/redstone-md/veil/core/internal/proxy"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/masquetr"
	"github.com/redstone-md/veil/core/internal/transport/quictr"
	"github.com/redstone-md/veil/core/internal/transport/realitytr"
	"github.com/redstone-md/veil/core/internal/transport/wsstr"
)

// EventType identifies a runtime event reported through the Listener
// callback.
type EventType int

// Event types match the values surfaced by the C-API; do not
// renumber.
const (
	EventConnected       EventType = 1
	EventDisconnected    EventType = 2
	EventError           EventType = 3
	EventTraffic         EventType = 4
	EventTransportSwitch EventType = 5
)

// Event is the structured payload delivered to a Listener. It is
// JSON-marshallable so the C-API and SDKs can pass it across FFI as
// a single string.
type Event struct {
	Type      EventType `json:"type"`
	Message   string    `json:"message,omitempty"`
	Transport string    `json:"transport,omitempty"`
	Remote    string    `json:"remote,omitempty"`
	BytesTx   int64     `json:"bytes_tx,omitempty"`
	BytesRx   int64     `json:"bytes_rx,omitempty"`
}

// Listener receives runtime events.
type Listener interface {
	OnEvent(Event)
}

// ListenerFunc adapts a function into a Listener.
type ListenerFunc func(Event)

// OnEvent satisfies Listener.
func (f ListenerFunc) OnEvent(e Event) { f(e) }

// Client is the runnable end of the embeddable client.
type Client struct {
	cfg        *config.ClientConfig
	logger     *slog.Logger
	listener   Listener
	directDial outbound.DialFunc

	mu      sync.Mutex
	cancel  context.CancelFunc
	running atomic.Bool

	bytesTx atomic.Int64
	bytesRx atomic.Int64

	// Live connection state for metrics / the in-process TUN dialer.
	sess       atomic.Pointer[session.Session]
	sessReady  chan struct{} // closed+replaced each time a session comes up
	readyMu    sync.Mutex
	transport  atomic.Pointer[string]
	remote     atomic.Pointer[string]
	since      atomic.Int64 // unix nanos the current session came up
	reconnects atomic.Int64
	rateTx     atomic.Int64 // bytes/s over the last ticker second
	rateRx     atomic.Int64
}

// Session returns the live session, or nil while (re)connecting.
func (c *Client) Session() *session.Session { return c.sess.Load() }

// WaitSession blocks until a session is up or ctx ends. In-process
// dialers use it so flows opened during a reconnect wait briefly
// instead of failing outright.
func (c *Client) WaitSession(ctx context.Context) (*session.Session, error) {
	for {
		if s := c.sess.Load(); s != nil {
			select {
			case <-s.Done():
			default:
				return s, nil
			}
		}
		c.readyMu.Lock()
		if c.sessReady == nil {
			c.sessReady = make(chan struct{})
		}
		ready := c.sessReady
		c.readyMu.Unlock()
		if s := c.sess.Load(); s != nil {
			select {
			case <-s.Done():
			default:
				return s, nil
			}
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (c *Client) setSession(s *session.Session, transport, remote string) {
	c.sess.Store(s)
	if s == nil {
		c.since.Store(0)
		return
	}
	c.transport.Store(&transport)
	c.remote.Store(&remote)
	c.since.Store(time.Now().UnixNano())
	c.readyMu.Lock()
	if c.sessReady != nil {
		close(c.sessReady)
	}
	c.sessReady = make(chan struct{})
	c.readyMu.Unlock()
}

// AddTraffic accounts bytes moved by an in-process front-end (the TUN
// dialer) that bypasses the SOCKS5 listener.
func (c *Client) AddTraffic(tx, rx int64) {
	if tx > 0 {
		c.bytesTx.Add(tx)
	}
	if rx > 0 {
		c.bytesRx.Add(rx)
	}
}

// New constructs a Client. cfg MUST already have been validated.
// listener is optional; pass nil for "no events".
func New(cfg *config.ClientConfig, logger *slog.Logger, listener Listener) *Client {
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{cfg: cfg, logger: logger, listener: listener}
}

// SetDirectDialer replaces how flows routed around the tunnel are
// dialed, e.g. with a socket the platform keeps out of its VPN. Call
// before Run; nil restores a plain net.Dialer.
func (c *Client) SetDirectDialer(dial outbound.DialFunc) {
	c.directDial = dial
}

// Run brings the client up and blocks until ctx is cancelled or any
// subsystem terminates.
func (c *Client) Run(ctx context.Context) error {
	if !c.running.CompareAndSwap(false, true) {
		return errors.New("client: already running")
	}
	defer c.running.Store(false)

	ctx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	defer cancel()

	socksAddr := c.cfg.SOCKS5Listen
	if socksAddr == "" {
		socksAddr = "127.0.0.1:1080"
	}

	staticKP, err := LoadStaticKey(c.cfg)
	if err != nil {
		return c.fail("static key", err)
	}
	c.logger.Info("client static key ready",
		"public_key_b64", crypto.EncodePublicKey(staticKP.Public),
	)

	serverPub, err := crypto.DecodePublicKey(c.cfg.ServerStaticKeyB64)
	if err != nil {
		return c.fail("server static key", err)
	}

	fb, err := BuildFallback(c.cfg, serverPub, c.logger)
	if err != nil {
		return c.fail("transports", err)
	}

	directRules, err := c.cfg.Routing.Rules()
	if err != nil {
		return c.fail("routing", err)
	}

	// Bind the SOCKS5 listener ONCE, outside the reconnect loop, so
	// applications pointing at it never see a closed port across
	// session reestablishments. The proxy holds an atomic.Pointer to
	// the active session — we hot-swap it on each successful reconnect.
	socksProxy := proxy.NewSOCKS5(nil, c.logger)
	socksProxy.SetRouter(outbound.New(directRules, c.directDial))
	socksProxy.SetByteCounter(func(tx, rx int64) {
		if tx > 0 {
			c.bytesTx.Add(tx)
		}
		if rx > 0 {
			c.bytesRx.Add(rx)
		}
	})
	socksErr := make(chan error, 1)
	go func() { socksErr <- socksProxy.ListenAndServe(ctx, socksAddr) }()

	if c.cfg.Decoy.Enabled {
		c.startDecoy(ctx, staticKP.Public)
	}

	// Periodic traffic event so SDK consumers can poll-free observe
	// throughput. Cheap; no allocation in the steady state.
	tickerStop := make(chan struct{})
	go c.trafficTicker(ctx, tickerStop)
	defer close(tickerStop)

	c.logger.Info("ready", "socks5", socksAddr)

	// Reconnect loop. Each iteration: race transports, handshake,
	// install fresh session in the SOCKS5 proxy, run until session
	// dies. On death (not ctx cancel), exp backoff + retry.
	return c.reconnectLoop(ctx, fb, staticKP, serverPub, socksProxy, socksErr)
}

// reconnectLoop is the heart of session resilience. It dials, runs,
// and restarts the encrypted session as long as ctx is alive. The
// SOCKS5 listener stays bound across iterations so user-facing
// applications never lose their proxy port; only the encrypted
// transport behind it churns.
func (c *Client) reconnectLoop(
	ctx context.Context,
	fb *transport.FallbackDialer,
	staticKP *crypto.Keypair,
	serverPub []byte,
	socksProxy *proxy.SOCKS5Server,
	socksErr <-chan error,
) error {
	const (
		minBackoff = 500 * time.Millisecond
		maxBackoff = 30 * time.Second
	)
	backoff := minBackoff
	attempt := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		attempt++
		conn, label, err := fb.Dial(ctx)
		if err != nil {
			c.logger.Warn("reconnect: transport dial failed",
				"err", err, "backoff", backoff, "attempt", attempt)
			c.emit(Event{Type: EventError, Message: "transport dial: " + err.Error()})
			if !sleepBackoff(ctx, backoff) {
				return nil
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}
		c.emit(Event{
			Type: EventTransportSwitch, Transport: label,
			Remote: conn.RemoteAddr().String(),
		})
		c.logger.Info("transport connected",
			"transport", label, "remote", conn.RemoteAddr().String(), "attempt", attempt)

		established, err := session.HandshakeAsInitiator(conn, *staticKP, serverPub)
		if err != nil {
			c.logger.Warn("reconnect: handshake failed",
				"err", err, "backoff", backoff)
			_ = conn.Close()
			c.emit(Event{Type: EventError, Message: "handshake: " + err.Error()})
			if !sleepBackoff(ctx, backoff) {
				return nil
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}

		// Backoff is NOT reset here: a server that completes the Noise
		// handshake and then drops us (unknown key, quota, overload)
		// would otherwise be hammered in a tight loop. It resets only
		// once a session has proven healthy (see stableSession below).
		sessStart := time.Now()
		c.logger.Info("session established")
		c.emit(Event{
			Type: EventConnected, Transport: label,
			Remote: conn.RemoteAddr().String(),
		})

		secure := session.NewSecureChannel(conn, established)
		var shaper session.Shaper
		if mp := mimicry.Profile(c.cfg.Mimicry); mp != mimicry.ProfileNone {
			shaper = mimicry.New(mp, 0)
		}
		sess := session.New(secure, session.Options{
			Role:   session.RoleClient,
			Logger: c.logger,
			Shaper: shaper,
		})
		// Hot-swap into the SOCKS5 listener so new accepts use the
		// fresh session immediately.
		socksProxy.SetSession(sess)
		c.setSession(sess, label, conn.RemoteAddr().String())
		c.logger.Info("transport cipher", "cipher", secure.Cipher().String())

		runErr := make(chan error, 1)
		go func() { runErr <- sess.Run() }()

		select {
		case err := <-runErr:
			c.setSession(nil, "", "")
			c.reconnects.Add(1)
			_ = sess.Close()
			_ = conn.Close()
			c.emit(Event{Type: EventDisconnected, Transport: label})
			if time.Since(sessStart) >= stableSession {
				// The session was healthy for a while: this is a
				// fresh outage, start the backoff ladder over.
				backoff = minBackoff
			}
			if cause := sess.CloseCause(); cause != nil {
				err = cause
			}
			if hint := diagnoseDeath(err, sess.BytesReceived(), time.Since(sessStart)); hint != "" {
				c.logger.Warn(hint)
				c.emit(Event{Type: EventError, Transport: label, Message: hint})
			}
			if err != nil {
				c.logger.Warn("session died, reconnecting",
					"err", err, "backoff", backoff)
			} else {
				// Clean close by the peer. Right after the handshake
				// this usually means the server rejected our key.
				c.logger.Warn("session closed by server, reconnecting",
					"lived", time.Since(sessStart).Round(time.Millisecond), "backoff", backoff)
			}
			if !sleepBackoff(ctx, backoff) {
				return nil
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		case err := <-socksErr:
			c.setSession(nil, "", "")
			_ = sess.Close()
			_ = conn.Close()
			if err != nil {
				return c.fail("socks5", err)
			}
			return nil
		case <-ctx.Done():
			c.setSession(nil, "", "")
			_ = sess.Close()
			_ = conn.Close()
			c.emit(Event{Type: EventDisconnected, Transport: label})
			return nil
		}
	}
}

// nextBackoff doubles the current delay up to a cap. A small jitter
// would be nicer (avoid thundering-herd reconnects across clients
// when a server reboots) but keep it deterministic for now.
// tcpBlockSuspect is the received-bytes ceiling under which a stalled
// session is attributed to the TSPU "16-20 KB" TCP block.
const tcpBlockSuspect = 64 * 1024

// diagnoseDeath turns a session death into an actionable hint for the
// user, or "" when there is nothing specific to say.
func diagnoseDeath(err error, received int64, lived time.Duration) string {
	if !errors.Is(err, session.ErrStalled) && !errors.Is(err, session.ErrKeepAliveTimeout) {
		return ""
	}
	if received <= tcpBlockSuspect {
		return fmt.Sprintf("connection froze after %d KB: this looks like the TSPU \"16-20 KB\" block "+
			"of the server's IP/ASN (common for Hetzner, OVH, AWS, DigitalOcean). Move the server to a "+
			"provider/ASN that is not blocked, put a Russian bridge node in front of it, or try another "+
			"transport (QUIC / WSS through a CDN)", received/1024)
	}
	return fmt.Sprintf("connection froze after %s (%d KB received): the path stopped passing traffic, "+
		"reconnecting", lived.Round(time.Second), received/1024)
}

// stableSession is how long a session must survive before its loss
// resets the reconnect backoff to the minimum.
const stableSession = 30 * time.Second

func nextBackoff(cur, max time.Duration) time.Duration {
	next := cur * 2
	if next > max {
		next = max
	}
	return next
}

// sleepBackoff sleeps for d or returns false if ctx is cancelled
// first. Caller treats false as "give up the loop entirely".
func sleepBackoff(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Stop signals a running Client to terminate. It is safe to call
// concurrently with Run, including before Run starts (no-op).
func (c *Client) Stop() {
	c.mu.Lock()
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// SOCKSAddr returns the host:port the client's SOCKS5 listener is
// bound to. Mirrors the resolution rules in Run() so callers can
// dial the listener (e.g. mobile tun2socks pipes) without re-
// parsing the configuration.
func (c *Client) SOCKSAddr() string {
	addr := c.cfg.SOCKS5Listen
	if addr == "" {
		addr = "127.0.0.1:1080"
	}
	return addr
}

// MetricsJSON returns a snapshot of the client's current metrics
// in JSON. Suitable for exposing across the C-API.
// Metrics is the live client snapshot exposed through MetricsJSON
// (and veil_get_metrics in libveil). Fields are additive: consumers
// must ignore keys they don't know.
type Metrics struct {
	Running    bool    `json:"running"`
	Connected  bool    `json:"connected"`
	Transport  string  `json:"transport,omitempty"`
	Remote     string  `json:"remote,omitempty"`
	Cipher     string  `json:"cipher,omitempty"`
	RTTMillis  float64 `json:"rtt_ms,omitempty"`
	UptimeSecs int64   `json:"uptime_s,omitempty"`
	Streams    int     `json:"streams"`
	Reconnects int64   `json:"reconnects"`
	BytesTx    int64   `json:"bytes_tx"`
	BytesRx    int64   `json:"bytes_rx"`
	RateTx     int64   `json:"rate_tx_bps"`
	RateRx     int64   `json:"rate_rx_bps"`
}

// Snapshot returns the current metrics.
func (c *Client) Snapshot() Metrics {
	m := Metrics{
		Running:    c.running.Load(),
		Reconnects: c.reconnects.Load(),
		BytesTx:    c.bytesTx.Load(),
		BytesRx:    c.bytesRx.Load(),
		RateTx:     c.rateTx.Load(),
		RateRx:     c.rateRx.Load(),
	}
	if s := c.sess.Load(); s != nil {
		m.Connected = true
		m.Cipher = s.Cipher().String()
		m.Streams = s.NumStreams()
		m.RTTMillis = float64(s.RTT().Microseconds()) / 1000
		if t := c.transport.Load(); t != nil {
			m.Transport = *t
		}
		if r := c.remote.Load(); r != nil {
			m.Remote = *r
		}
		if since := c.since.Load(); since > 0 {
			m.UptimeSecs = int64(time.Since(time.Unix(0, since)).Seconds())
		}
	}
	return m
}

// MetricsJSON renders Snapshot as JSON.
func (c *Client) MetricsJSON() string {
	b, _ := json.Marshal(c.Snapshot())
	return string(b)
}

func (c *Client) emit(e Event) {
	if c.listener == nil {
		return
	}
	c.listener.OnEvent(e)
}

func (c *Client) fail(stage string, err error) error {
	wrapped := fmt.Errorf("%s: %w", stage, err)
	c.emit(Event{Type: EventError, Message: wrapped.Error()})
	return wrapped
}

func (c *Client) trafficTicker(ctx context.Context, stop chan struct{}) {
	t := time.NewTicker(1 * time.Second)
	defer t.Stop()
	var lastTx, lastRx int64
	for {
		select {
		case <-t.C:
			tx, rx := c.bytesTx.Load(), c.bytesRx.Load()
			c.rateTx.Store(tx - lastTx)
			c.rateRx.Store(rx - lastRx)
			lastTx, lastRx = tx, rx
			c.emit(Event{
				Type:    EventTraffic,
				BytesTx: c.bytesTx.Load(),
				BytesRx: c.bytesRx.Load(),
			})
		case <-ctx.Done():
			return
		case <-stop:
			return
		}
	}
}

func (c *Client) startDecoy(ctx context.Context, userKey []byte) {
	dc := c.cfg.Decoy
	pool := snipool.New()
	region := snipool.Region(dc.Region)
	fp := utlsdial.Fingerprint(dc.Fingerprint)
	if fp == "" {
		fp = utlsdial.FingerprintChromeAuto
	}
	eng := decoy.New(pool, decoy.Config{
		Region:      region,
		UserKey:     string(userKey),
		ShardSize:   dc.ShardSize,
		Concurrency: dc.Concurrency,
		IntervalMS:  dc.IntervalMS,
		Fingerprint: fp,
	}, c.logger)
	go func() {
		if err := eng.Run(ctx); err != nil {
			c.logger.Warn("decoy engine stopped", "err", err)
		}
	}()
}

// LoadStaticKey returns the client's Noise static keypair from the
// inline key or the key file (created on first use).
func LoadStaticKey(cfg *config.ClientConfig) (*crypto.Keypair, error) {
	if cfg.StaticKeyInlineB64 != "" {
		priv, err := base64.StdEncoding.DecodeString(cfg.StaticKeyInlineB64)
		if err != nil {
			return nil, fmt.Errorf("decode inline static key: %w", err)
		}
		return crypto.KeypairFromPrivate(priv)
	}
	return crypto.LoadOrCreateKeypair(cfg.StaticKeyPath)
}

// BuildFallback assembles the racing multi-transport dialer for every
// server entry of cfg. Shared by the client and by bridge upstreams.
func BuildFallback(cfg *config.ClientConfig, serverPub []byte, logger *slog.Logger) (*transport.FallbackDialer, error) {
	fb := transport.NewFallback(logger)
	for i, s := range cfg.Servers {
		d, err := buildDialer(s, serverPub)
		if err != nil {
			return nil, fmt.Errorf("servers[%d]: %w", i, err)
		}
		fb.Add(string(s.Type), s.Addr, d)
	}
	return fb, nil
}

func buildDialer(s config.ClientServer, serverStaticPub []byte) (transport.Dialer, error) {
	switch s.Type {
	case config.TransportQUIC:
		return quictr.NewDialer(), nil
	case config.TransportWSS:
		dc := wsstr.DialConfig{
			SNI:                s.SNI,
			Path:               s.Path,
			InsecureSkipVerify: s.InsecureSkipVerify(),
		}
		if s.Fingerprint != "off" {
			fp := utlsdial.FingerprintChromeAuto
			if s.Fingerprint != "" {
				fp = utlsdial.Fingerprint(s.Fingerprint)
			}
			hello, err := utlsdial.HelloID(fp)
			if err != nil {
				return nil, err
			}
			dc.UserAgent = utlsdial.UserAgent(hello)
			insecure := s.InsecureSkipVerify()
			dc.TLSDial = func(ctx context.Context, network, addr, sni string) (net.Conn, error) {
				return utlsdial.Dial(ctx, network, addr, utlsdial.Options{
					Fingerprint:        fp,
					SNI:                sni,
					InsecureSkipVerify: insecure,
					NextProtos:         []string{"http/1.1"},
				})
			}
		}
		return wsstr.NewDialer(dc), nil
	case config.TransportReality:
		secret, err := realitytr.DeriveAuthSecret(serverStaticPub)
		if err != nil {
			return nil, err
		}
		fp := utlsdial.Fingerprint(s.Fingerprint)
		switch fp {
		case "off":
			fp = ""
		case utlsdial.FingerprintRandomized, "randomized":
			return nil, fmt.Errorf("reality: fingerprint %q is not supported — randomised ClientHellos often "+
				"lack TLS 1.3, which Reality requires; use \"rotate\" (random realistic browser per connection) "+
				"or chrome / firefox / safari / edge / ios", s.Fingerprint)
		case "rotate":
			return realitytr.NewDialer(realitytr.DialConfig{Secret: secret, SNI: s.SNI, Rotate: true}), nil
		}
		hello, err := utlsdial.HelloID(fp)
		if err != nil {
			return nil, err
		}
		return realitytr.NewDialer(realitytr.DialConfig{
			Secret:      secret,
			SNI:         s.SNI,
			Fingerprint: hello,
		}), nil
	case config.TransportMASQUE:
		return masquetr.NewDialer(masquetr.DialConfig{
			ProxyAddr:          s.Addr,
			Path:               s.Path,
			SNI:                s.SNI,
			InsecureSkipVerify: s.InsecureSkipVerify(),
		}), nil
	default:
		return nil, fmt.Errorf("unknown transport type %q", s.Type)
	}
}
