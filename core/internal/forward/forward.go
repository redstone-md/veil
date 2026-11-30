// Package forward implements server-side stream handling: for each
// accepted Veil stream it dials the requested target host:port and
// pipes the two byte streams together until either side closes.
//
// An optional Accountant hook is invoked for every byte that crosses
// the proxy, in either direction. The serve subcommand binds this
// hook to the user store to maintain per-user monthly usage and
// enforce per-user quotas.
package forward

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/relay"
	"github.com/redstone-md/veil/core/internal/session"
)

// UDPIdleTimeout closes a server-side UDP relay socket after this
// long without traffic in either direction. Keeps short-lived flows
// (DNS lookups, STUN probes) from leaking sockets indefinitely.
const UDPIdleTimeout = 90 * time.Second

// DialTimeout caps the time spent connecting to an upstream target.
const DialTimeout = 15 * time.Second

// Accountant receives per-direction byte counts for every accepted
// stream. Implementations MUST be cheap (the Add call lands on the
// hot path) and MUST be safe for concurrent use.
type Accountant interface {
	// Add reports n bytes transferred. Direction is "tx" for client
	// → upstream and "rx" for upstream → client.
	Add(direction string, n int)
	// QuotaExceeded reports whether further forwarding is allowed.
	// When true, the forward server tears the stream down with
	// io.EOF on the next byte.
	QuotaExceeded() bool
}

// Server runs the AcceptStream loop on a session and forwards each
// accepted stream to its target address.
type Server struct {
	sess       *session.Session
	logger     *slog.Logger
	dialer     *net.Dialer
	accountant Accountant
	upstream   StreamOpener
	direct     func(frame.Address) bool
	tunnel     func(context.Context, *session.Stream)
}

// StreamOpener opens a stream on another Veil session — a bridge's
// upstream group (see internal/upstream).
type StreamOpener interface {
	Open(ctx context.Context, target frame.Address, typ frame.StreamType) (*session.Stream, error)
}

// Options configures NewServer.
type Options struct {
	Logger     *slog.Logger
	Dialer     *net.Dialer
	Accountant Accountant

	// Upstream, when set, carries streams onward over a bridge's
	// multiplexed upstream sessions instead of dialing the target
	// from this host ("relay" bridge mode).
	Upstream StreamOpener
	// Direct, when set together with Upstream, selects targets that
	// are dialed directly from this host anyway (e.g. domestic sites
	// on a Russian bridge).
	Direct func(frame.Address) bool
	// Tunnel handles StreamTypeTunnel streams: a bridge forwarding a
	// whole client session. nil rejects them.
	Tunnel func(context.Context, *session.Stream)
	// AllowPrivateTargets permits targets in loopback, private,
	// link-local, CGNAT and other non-public ranges. Off by default:
	// otherwise any authenticated client can reach services bound to
	// the server's localhost or LAN (admin API, cloud metadata at
	// 169.254.169.254, a bridge's internal endpoints).
	AllowPrivateTargets bool
}

// NewServer constructs a forwarding server bound to sess. Pass a nil
// Options is allowed; sensible defaults are used.
func NewServer(sess *session.Session, opts Options) *Server {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Dialer == nil {
		opts.Dialer = &net.Dialer{Timeout: DialTimeout}
	}
	d := opts.Dialer
	if !opts.AllowPrivateTargets {
		guarded := *d
		// Checked on the resolved address of every connection attempt,
		// so DNS names pointing at private space (rebinding) are
		// caught too.
		guarded.Control = denyNonPublic
		d = &guarded
	}
	return &Server{
		sess:       sess,
		logger:     opts.Logger,
		dialer:     d,
		accountant: opts.Accountant,
		upstream:   opts.Upstream,
		direct:     opts.Direct,
		tunnel:     opts.Tunnel,
	}
}

// Run blocks accepting streams until ctx is cancelled or the session
// fails. Errors per-stream are logged but do not terminate the loop.
func (s *Server) Run(ctx context.Context) error {
	for {
		st, err := s.sess.AcceptStream(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		go s.handle(ctx, st)
	}
}

func (s *Server) handle(ctx context.Context, st *session.Stream) {
	// Reset, not Close: once we are done the stream must leave the
	// session even if the peer never closes its side.
	defer st.Reset()

	target := st.Target().String()
	logger := s.logger.With("stream", st.ID(), "target", target)

	if s.accountant != nil && s.accountant.QuotaExceeded() {
		logger.Info("stream rejected: quota exceeded")
		return
	}

	if st.Type() == frame.StreamTypeTunnel {
		if s.tunnel == nil {
			logger.Debug("tunnel stream rejected: tunnels disabled")
			return
		}
		s.tunnel(ctx, st)
		return
	}

	if s.upstream != nil && (s.direct == nil || !s.direct(st.Target())) {
		s.viaUpstream(ctx, st, logger)
		return
	}

	if st.Type() == frame.StreamTypeDatagram {
		s.handleDatagram(ctx, st, logger)
		return
	}

	upstream, err := s.dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		// Debug, not Warn: destinations are user browsing data.
		logger.Debug("dial upstream failed", "err", err)
		return
	}
	defer upstream.Close()
	logger.Debug("upstream connected")

	// upstream → client is "rx", client → upstream is "tx".
	relay.Pipe(st, upstream, counter(s.accountant, "rx"), counter(s.accountant, "tx"))
}

// viaUpstream carries a stream (reliable or datagram — the bytes are
// relayed verbatim) onward over the bridge's upstream sessions.
func (s *Server) viaUpstream(ctx context.Context, st *session.Stream, logger *slog.Logger) {
	up, err := s.upstream.Open(ctx, st.Target(), st.Type())
	if err != nil {
		logger.Warn("upstream open failed", "err", err)
		return
	}
	defer up.Reset()
	// client → exit is "tx", exit → client is "rx".
	relay.PipeStreams(st, up, counter(s.accountant, "tx"), counter(s.accountant, "rx"))
}

// handleDatagram services a Datagram (UDP-relay) stream. Reads len-
// prefixed records from the stream and forwards each as a UDP packet
// to st.Target(); reads UDP responses from the same socket and sends
// them back len-prefixed. The relay socket is closed when the stream
// closes or after UDPIdleTimeout of inactivity.
func (s *Server) handleDatagram(ctx context.Context, st *session.Stream, logger *slog.Logger) {
	target := st.Target().String()
	nc, err := s.dialer.DialContext(ctx, "udp", target)
	if err != nil {
		logger.Debug("udp dial failed", "err", err)
		return
	}
	conn, ok := nc.(*net.UDPConn)
	if !ok {
		_ = nc.Close()
		return
	}
	defer func() { _ = conn.Close() }()
	logger.Debug("udp relay open")

	var lastActivity atomic.Int64
	lastActivity.Store(time.Now().UnixNano())
	touch := func() { lastActivity.Store(time.Now().UnixNano()) }

	// Stream → UDP (client → upstream)
	streamDone := make(chan struct{})
	go func() {
		defer close(streamDone)
		buf := bufpool.Get(session.MaxDatagramSize)
		defer bufpool.Put(buf)
		for {
			n, err := session.ReadDatagram(st, buf)
			if err != nil {
				if !errors.Is(err, io.EOF) && !errors.Is(err, session.ErrStreamClosed) {
					logger.Debug("udp tx read", "err", err)
				}
				return
			}
			if s.accountant != nil {
				if s.accountant.QuotaExceeded() {
					return
				}
				s.accountant.Add("tx", n)
			}
			touch()
			if _, err := conn.Write(buf[:n]); err != nil {
				logger.Debug("udp tx write", "err", err)
				return
			}
		}
	}()

	// UDP → Stream (upstream → client)
	udpDone := make(chan struct{})
	go func() {
		defer close(udpDone)
		buf := bufpool.Get(session.MaxDatagramSize)
		defer bufpool.Put(buf)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(UDPIdleTimeout))
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					// Idle: only exit if the stream side is also quiet.
					if time.Since(time.Unix(0, lastActivity.Load())) > UDPIdleTimeout {
						return
					}
					continue
				}
				logger.Debug("udp rx read", "err", err)
				return
			}
			if s.accountant != nil {
				s.accountant.Add("rx", n)
			}
			touch()
			if err := session.WriteDatagram(st, buf[:n]); err != nil {
				logger.Debug("udp rx write", "err", err)
				return
			}
		}
	}()

	select {
	case <-streamDone:
	case <-udpDone:
	case <-ctx.Done():
	}
	_ = conn.Close()
}

// counter adapts an Accountant to a relay.Counter for one direction.
func counter(acc Accountant, dir string) relay.Counter {
	if acc == nil {
		return nil
	}
	return func(n int) bool {
		if acc.QuotaExceeded() {
			return false
		}
		acc.Add(dir, n)
		return true
	}
}

// errNonPublic is returned for targets in non-public address space.
var errNonPublic = errors.New("forward: target address is not public (allow_private_targets is off)")

// denyNonPublic is a net.Dialer Control hook rejecting connections to
// loopback, private, link-local, CGNAT, multicast and unspecified
// addresses.
func denyNonPublic(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if !IsPublic(ip) {
		return errNonPublic
	}
	return nil
}

// nonPublic lists special-purpose ranges (RFC 6890 and successors)
// that IsGlobalUnicast does not exclude, plus IPv6 prefixes that embed
// an IPv4 address (which could smuggle 127.0.0.1 or 10/8 past a
// v6-only check).
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // CGNAT
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved + broadcast
	netip.MustParsePrefix("::/96"),           // IPv4-compatible (deprecated)
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 well-known
	netip.MustParsePrefix("64:ff9b:1::/48"),  // NAT64 local-use
	netip.MustParsePrefix("100::/64"),        // discard-only
	netip.MustParsePrefix("2001::/32"),       // Teredo
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("2002::/16"),       // 6to4
	netip.MustParsePrefix("fec0::/10"),       // site-local (deprecated)
}

// IsPublic reports whether ip is a globally routable unicast address.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() ||
		ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
