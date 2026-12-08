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
	// EventDeviceLimit: the user's device limit is reached, so the node
	// gave this device a session that only lists and removes devices.
	// Sent once per such session; a later EventConnected without it
	// means the device was admitted.
	EventDeviceLimit EventType = 7
	// EventProfileUpdate: the panel sent a new node directory. Message
	// is the profile's veil:// link with it, user key included, for the
	// host to store in place of the old one.
	EventProfileUpdate EventType = 8
	// EventNoNodes: whether the subscription, or the chosen group or
	// node, has a node to connect to. Message "1": none, and the client
	// waits for the directory to change; "0": it has one again. Hosts
	// read an empty Message as "1", as sent before "0" existed.
	EventNoNodes EventType = 9
)

// Event is the structured payload delivered to a Listener. It is
// JSON-marshallable so the C-API and SDKs can pass it across FFI as
// a single string.
type Event struct {
	Type EventType `json:"type"`
	// Message: an error's text, without the addresses it names; for
	// EventProfileUpdate, the new link.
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

	// choice is the nodes Run picks from (SetNodeChoice); picker is
	// Run's live picker, for SetLoad and SetNodes, nil between runs.
	// onNoNodes is OnNoNodes's hook, and noNodesNow what it last heard.
	choice     NodeChoice
	picker     atomic.Pointer[NodePicker]
	onNoNodes  func(none bool)
	noNodesNow atomic.Bool

	// cfgMu guards the config's node fields, which a hello's directory
	// replaces during Run.
	cfgMu sync.Mutex

	// The device announced in each handshake (SetDevice), its ID derived
	// once Run knows the user's key; nil announces none.
	devicePlatform, deviceName string
	device                     atomic.Pointer[session.Device]
	// limited: the live session only manages devices (control.go).
	// removed: this device was removed, so the client stops. wake asks
	// the reconnect loop to act on either at once.
	limited atomic.Bool
	removed atomic.Bool
	wake    chan struct{}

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

// New constructs a Client. cfg MUST already have been validated. While
// the client runs, a node directory from the panel replaces cfg's nodes
// and servers (EventProfileUpdate). listener is optional; pass nil for
// "no events".
func New(cfg *config.ClientConfig, logger *slog.Logger, listener Listener) *Client {
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{
		cfg: cfg, logger: logger, listener: listener,
		handshakeTimeout: defaultHandshakeTimeout,
		wake:             make(chan struct{}, 1),
	}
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

// SetNodeChoice limits Run to the nodes and transport of choice. Call
// before Run.
func (c *Client) SetNodeChoice(choice NodeChoice) { c.choice = choice }

// SetLoad passes each node's live session count (node ID -> sessions)
// to the running client's picker; it weighs on the next move between
// nodes. Safe to call during Run; between runs it is a no-op, as the
// next Run starts from the config.
func (c *Client) SetLoad(load map[string]int) {
	if p := c.picker.Load(); p != nil {
		p.SetLoad(load)
	}
}

// SetNodes replaces the running client's node directory, which its node
// choice then applies to. The current node is kept while the directory
// still has it; otherwise the next reconnect picks again. Safe to call
// during Run; between runs it is a no-op, as the next Run starts from the
// config.
func (c *Client) SetNodes(nodes []config.ClientNode) {
	if p := c.picker.Load(); p != nil {
		p.SetNodes(nodes)
	}
}

// OnNoNodes sets fn to hear when the running client is left without a
// node to connect to (true), after the directory lost every node of its
// choice, and when it has one again (false). The client keeps waiting
// meanwhile. Call before Run.
func (c *Client) OnNoNodes(fn func(none bool)) { c.onNoNodes = fn }

// noNodes reports a change in whether the client has a node to connect
// to: EventNoNodes ("1" when it has none left, "0" when it has one
// again) and the OnNoNodes hook. Repeats of the same state are dropped.
func (c *Client) noNodes(none bool) {
	if c.noNodesNow.Swap(none) == none {
		return
	}
	message := "0"
	if none {
		message = "1"
	}
	c.emit(Event{Type: EventNoNodes, Message: message})
	if c.onNoNodes != nil {
		c.onNoNodes(none)
	}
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

	picker := NewNodePicker(c.nodeList(), c.choice, nil, nil)
	nodes := newNodeDialers(picker, func(servers []config.ClientServer, pub []byte) (*transport.FallbackDialer, error) {
		return BuildFallback(servers, pub, c.logger)
	}, c.logger)
	if err := nodes.prepare(); err != nil {
		c.emitError(err)
		return err
	}
	c.picker.Store(picker)
	defer c.picker.Store(nil)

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

	// Reconnect loop. Each iteration: pick a node, race its
	// transports, handshake, install fresh session in the SOCKS5
	// proxy, run until session dies. On death (not ctx cancel), exp
	// backoff + retry.
	return c.reconnectLoop(ctx, nodes, staticKP, socksProxy, socksErr)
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
	// DeviceLimit: the user's device limit holds this session to
	// managing devices (EventDeviceLimit), so it carries no traffic.
	DeviceLimit bool `json:"device_limit,omitempty"`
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
		m.DeviceLimit = c.limited.Load()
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
