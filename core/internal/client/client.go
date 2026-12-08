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
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/applog"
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
	// EventStopped: the session is down for good. Client never emits
	// it; its host (libveil) does once Run returns on its own.
	EventStopped EventType = 6
)

// Event is the structured payload delivered to a Listener. It is
// JSON-marshallable so the C-API and SDKs can pass it across FFI as
// a single string.
type Event struct {
	Type EventType `json:"type"`
	// Message: an error's text, without the addresses it names.
	Message   string `json:"message,omitempty"`
	Transport string `json:"transport,omitempty"`
	Remote    string `json:"remote,omitempty"`
	BytesTx   int64  `json:"bytes_tx,omitempty"`
	BytesRx   int64  `json:"bytes_rx,omitempty"`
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
	noSOCKS5   bool
	recvBudget uint32                          // session.Options.RecvBudget
	router     atomic.Pointer[outbound.Router] // set by Run

	// handshakeTimeout bounds the session handshake over a connected
	// transport (defaultHandshakeTimeout unless a test sets it).
	handshakeTimeout time.Duration

	mu      sync.Mutex
	cancel  context.CancelFunc
	running atomic.Bool

	bytesTx atomic.Int64
	bytesRx atomic.Int64

	// Live connection state for metrics / the in-process TUN dialer.
	sess       atomic.Pointer[session.Session]
	conn       atomic.Pointer[transport.Conn] // the live session's transport
	sessReady  chan struct{}                  // closed+replaced each time a session comes up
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

// PathStats reports the path of the live session's transport; false
// while reconnecting or when the transport cannot tell.
func (c *Client) PathStats() (transport.PathStats, bool) {
	conn := c.conn.Load()
	if conn == nil {
		return transport.PathStats{}, false
	}
	ps, ok := (*conn).(transport.PathStatser)
	if !ok {
		return transport.PathStats{}, false
	}
	return ps.PathStats()
}

// logSocketBuffers logs the new session's outer TCP buffer sizes. It
// is an error where the dialer sizes buffers and the kernel refused
// even transport.SocketBufferFloor. QUIC has no such socket and logs
// nothing.
func (c *Client) logSocketBuffers(ctx context.Context) {
	ps, ok := c.PathStats()
	if !ok || ps.RecvBuf == 0 {
		return
	}
	level := slog.LevelInfo
	if transport.SizesSocketBuffers && min(ps.RecvBuf, ps.SendBuf) < transport.SocketBufferFloor {
		level = slog.LevelError
	}
	c.logger.Log(ctx, level, "transport socket buffers", "rcv", ps.RecvBuf, "snd", ps.SendBuf)
}

// Router returns the router of the client's direct rules, shared by
// the SOCKS5 proxy and in-process TUN dialers. It is nil until Run
// builds it; a nil Router sends every flow through the tunnel.
func (c *Client) Router() *outbound.Router { return c.router.Load() }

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

// setSession publishes the live session s, carried by conn over the
// transport named label; a nil s says there is none.
func (c *Client) setSession(s *session.Session, conn transport.Conn, label string) {
	c.sess.Store(s)
	if s == nil {
		c.conn.Store(nil)
		c.since.Store(0)
		return
	}
	remote := conn.RemoteAddr().String()
	c.conn.Store(&conn)
	c.transport.Store(&label)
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
	return &Client{cfg: cfg, logger: logger, listener: listener, handshakeTimeout: defaultHandshakeTimeout}
}

// SetDirectDialer replaces how flows routed around the tunnel are
// dialed, e.g. with a socket the platform keeps out of its VPN. Call
// before Run; nil restores a plain net.Dialer.
func (c *Client) SetDirectDialer(dial outbound.DialFunc) {
	c.directDial = dial
}

// DisableSOCKS5 keeps Run from binding the local SOCKS5 listener, for
// hosts that carry traffic in-process (the mobile TUN pipes). Call
// before Run.
func (c *Client) DisableSOCKS5() { c.noSOCKS5 = true }

// LimitReceive caps how much its sessions' stream windows may grow in
// total (session.Options.RecvBudget), and one stream's window at half
// of it so no single flow takes it all, for hosts whose memory is
// tight.
// Call before Run.
func (c *Client) LimitReceive(budget uint32) { c.recvBudget = budget }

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

	// Until nodes can be chosen, a multi-node config connects to its first.
	node := c.cfg.NodeList()[0]
	serverPub, err := crypto.DecodePublicKey(node.ServerStaticKeyB64)
	if err != nil {
		return c.fail("server static key", err)
	}

	nodeCfg := *c.cfg
	nodeCfg.Servers = node.Servers
	fb, err := BuildFallback(&nodeCfg, serverPub, c.logger)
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
	router := outbound.New(directRules, c.directDial)
	c.router.Store(router)
	socksProxy.SetRouter(router)
	socksProxy.SetByteCounter(func(tx, rx int64) {
		if tx > 0 {
			c.bytesTx.Add(tx)
		}
		if rx > 0 {
			c.bytesRx.Add(rx)
		}
	})
	// Without a listener socksErr never fires; the proxy object still
	// holds the session for SetSession calls.
	socksErr := make(chan error, 1)
	if !c.noSOCKS5 {
		go func() { socksErr <- socksProxy.ListenAndServe(ctx, socksAddr) }()
	}

	if c.cfg.Decoy.Enabled {
		c.startDecoy(ctx, staticKP.Public)
	}

	// Periodic traffic event so SDK consumers can poll-free observe
	// throughput. Cheap; no allocation in the steady state.
	tickerStop := make(chan struct{})
	go c.trafficTicker(ctx, tickerStop)
	defer close(tickerStop)

	if c.noSOCKS5 {
		c.logger.Info("ready")
	} else {
		c.logger.Info("ready", "socks5", socksAddr)
	}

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
		conn, backend, err := fb.Dial(ctx)
		if err != nil {
			c.logger.Warn("reconnect: transport dial failed",
				"err", err, "backoff", backoff, "attempt", attempt)
			c.emitError(fmt.Errorf("transport dial: %w", err))
			if !sleepBackoff(ctx, backoff) {
				return nil
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}
		label := backend.Label
		c.emit(Event{
			Type: EventTransportSwitch, Transport: label,
			Remote: conn.RemoteAddr().String(),
		})
		c.logger.Info("transport connected",
			"transport", label, "remote", conn.RemoteAddr().String(), "attempt", attempt)

		established, err := Handshake(ctx, conn, staticKP, serverPub, c.handshakeTimeout, nil)
		if errors.Is(err, ErrHandshakeTimeout) {
			// The transport let the connection through and then carried
			// nothing: try the others first next time.
			fb.HoldBack(backend)
			err = fmt.Errorf("no answer from the server over %s in %s", label, c.handshakeTimeout)
		}
		if err != nil {
			c.logger.Warn("reconnect: handshake failed",
				"err", err, "backoff", backoff)
			_ = conn.Close()
			c.emitError(fmt.Errorf("handshake: %w", err))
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
		// What the server denies goes direct from the session's first
		// flow on.
		c.router.Load().SetRequired(requiredRules(established.DenyPolicy, c.logger))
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
			Role:            session.RoleClient,
			Logger:          c.logger,
			Shaper:          shaper,
			RecvBudget:      c.recvBudget,
			MaxStreamWindow: c.recvBudget / 2,
		})
		// Hot-swap into the SOCKS5 listener so new accepts use the
		// fresh session immediately.
		socksProxy.SetSession(sess)
		c.setSession(sess, conn, label)
		c.logger.Info("transport cipher", "cipher", secure.Cipher().String(),
			"aes_gcm_mb_s", crypto.AESGCMThroughput())
		c.logSocketBuffers(ctx)

		runErr := make(chan error, 1)
		go func() { runErr <- sess.Run() }()

		select {
		case err := <-runErr:
			c.setSession(nil, nil, "")
			c.reconnects.Add(1)
			_ = sess.Close()
			_ = conn.Close()
			c.emit(Event{Type: EventDisconnected, Transport: label})
			lived := time.Since(sessStart)
			if lived >= stableSession {
				// The session was healthy for a while: this is a
				// fresh outage, start the backoff ladder over, with
				// every transport back in its place.
				backoff = minBackoff
				fb.Release()
			}
			if cause := sess.CloseCause(); cause != nil {
				err = cause
			}
			if lived < stableSession && Froze(err) {
				// The path stopped carrying this transport soon after
				// it connected; the next race tries the others first.
				fb.HoldBack(backend)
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
			c.setSession(nil, nil, "")
			_ = sess.Close()
			_ = conn.Close()
			if err != nil {
				return c.fail("socks5", err)
			}
			return nil
		case <-ctx.Done():
			c.setSession(nil, nil, "")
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
	if !Froze(err) {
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

// Froze reports whether a session died because the path went silent,
// as opposed to an error or a close either side chose. A session that
// froze soon after it connected should have its transport held back.
func Froze(err error) bool {
	return errors.Is(err, session.ErrStalled) || errors.Is(err, session.ErrKeepAliveTimeout)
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
	// DirectRequired: the connected server denies a preset this client
	// knows (preset:ru), so its targets go direct whatever the local
	// routing rules say.
	DirectRequired bool `json:"direct_required,omitempty"`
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
		m.DirectRequired = c.router.Load().HasRequired()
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
	c.emitError(wrapped)
	return wrapped
}

// emitError reports err as an EventError. Its Message, which hosts
// show and log, names no address (applog.ErrorText).
func (c *Client) emitError(err error) {
	c.emit(Event{Type: EventError, Message: applog.ErrorText(err)})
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
