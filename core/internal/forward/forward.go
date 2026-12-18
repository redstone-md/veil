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
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/relay"
	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
)

// UDPIdleTimeout closes a server-side UDP relay socket after this
// long without traffic in either direction. Keeps short-lived flows
// (DNS lookups, STUN probes) from leaking sockets indefinitely.
const UDPIdleTimeout = 90 * time.Second

// DialTimeout caps the time spent connecting to an upstream target.
const DialTimeout = 15 * time.Second

// minDialAttempt is the least time one address of a resolved target
// gets when DialTimeout is split between them (net.Dialer's floor).
const minDialAttempt = 2 * time.Second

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
	deny       *route.Rules
	controls   control.Handler
	limited    bool
	// lookup resolves a target name to its addresses (the dialer's
	// resolver).
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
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
	// Deny lists targets this host refuses to dial (an exit's deny
	// policy): matching TCP and datagram streams are closed at once.
	// Domain rules are checked on the target name, network rules on
	// every address it resolves to: one denied address refuses the
	// name. Streams relayed to an upstream are left to that exit's
	// policy.
	Deny *route.Rules
	// Control answers StreamTypeControl streams; nil closes them.
	Control control.Handler
	// Limited restricts the session to control streams: every other
	// stream is closed at once, with nothing dialed or forwarded.
	Limited bool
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
	refuse := errPrivateTarget
	if opts.AllowPrivateTargets {
		refuse = nil
	}
	if control := dialGuard(refuse, opts.Deny); control != nil {
		guarded := *d
		guarded.Control = control
		d = &guarded
	}
	resolver := d.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return &Server{
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return resolver.LookupNetIP(ctx, "ip", host)
		},
		sess:       sess,
		logger:     opts.Logger,
		dialer:     d,
		accountant: opts.Accountant,
		upstream:   opts.Upstream,
		direct:     opts.Direct,
		tunnel:     opts.Tunnel,
		deny:       opts.Deny,
		controls:   opts.Control,
		limited:    opts.Limited,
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
	defer st.Close()

	target := st.Target().String()
	logger := s.logger.With("stream", st.ID(), "target", target)

	if st.Type() == frame.StreamTypeControl {
		if s.controls == nil {
			logger.Debug("control stream rejected: no handler")
			return
		}
		switch err := control.Serve(ctx, st, s.controls); {
		case errors.Is(err, control.ErrInternal):
			logger.Warn("control request failed", "err", err)
		case err != nil:
			logger.Debug("control stream", "err", err)
		}
		return
	}
	if s.limited {
		logger.Debug("stream rejected: limited session")
		return
	}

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

	if rule, ok := s.deny.Match(st.Target()); ok {
		s.logDenied(st, rule, netip.Addr{})
		return
	}

	if st.Type() == frame.StreamTypeDatagram {
		s.handleDatagram(ctx, st, logger)
		return
	}

	upstream, err := s.dial(ctx, "tcp", st.Target())
	if err != nil {
		s.logDialError(st, logger, "dial upstream failed", err)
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
	defer up.Close()
	// client → exit is "tx", exit → client is "rx".
	relay.PipeStreams(st, up, counter(s.accountant, "tx"), counter(s.accountant, "rx"))
}

// handleDatagram services a Datagram (UDP-relay) stream. Reads len-
// prefixed records from the stream and forwards each as a UDP packet
// to st.Target(); reads UDP responses from the same socket and sends
// them back len-prefixed. The relay socket is closed when the stream
// closes or after UDPIdleTimeout of inactivity.
func (s *Server) handleDatagram(ctx context.Context, st *session.Stream, logger *slog.Logger) {
	nc, err := s.dial(ctx, "udp", st.Target())
	if err != nil {
		s.logDialError(st, logger, "udp dial failed", err)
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

// dial connects to target over network ("tcp", "udp"). When the deny
// policy lists networks, a name is resolved here and refused whole if
// any of its addresses is denied: left to the dialer, the denied ones
// would only be skipped and the name reached through the rest. The
// vetted addresses are then dialed in turn, all within DialTimeout,
// each given a share of what is left (at least minDialAttempt).
// The dialer's Control hook checks every address again regardless.
func (s *Server) dial(ctx context.Context, network string, target frame.Address) (net.Conn, error) {
	if target.IP != nil || !s.deny.HasNetworks() {
		return s.dialer.DialContext(ctx, network, target.String())
	}
	ctx, cancel := context.WithTimeout(ctx, DialTimeout)
	defer cancel()
	addrs, err := s.lookup(ctx, target.Host)
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		if rule, ok := s.deny.MatchAddr(a); ok {
			return nil, &deniedError{addr: a, rule: rule}
		}
	}
	deadline, _ := ctx.Deadline()
	var errs []error
	for i, a := range addrs {
		// Split the time left between the addresses still to try, as
		// net.Dialer does, so one that blackholes can't starve the rest.
		share := max(time.Until(deadline)/time.Duration(len(addrs)-i), minDialAttempt)
		attempt, cancelAttempt := context.WithTimeout(ctx, share)
		c, err := s.dialer.DialContext(attempt, network, netip.AddrPortFrom(a.Unmap(), target.Port).String())
		cancelAttempt()
		if err == nil {
			return c, nil
		}
		errs = append(errs, err)
		if ctx.Err() != nil {
			break
		}
	}
	if len(errs) == 0 {
		return nil, fmt.Errorf("forward: %s resolves to no address", target.Host)
	}
	return nil, errors.Join(errs...)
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

// ErrNonPublic is returned for a dial to non-public address space.
var ErrNonPublic = errors.New("dial refused: the address is not public")

// errPrivateTarget refuses a client's dial to non-public address space,
// naming the setting that allows it.
var errPrivateTarget = fmt.Errorf("%w (allow_private_targets is off)", ErrNonPublic)

// deniedError is a dial the deny policy refused: the resolved address
// and the network rule it falls in.
type deniedError struct {
	addr netip.Addr
	rule string
}

func (e *deniedError) Error() string {
	return fmt.Sprintf("forward: %s is in denied network %s", e.addr, e.rule)
}

// dialGuard returns a net.Dialer Control hook that vets the resolved
// address of every connection attempt, so names pointing at private
// space (DNS rebinding) or at a denied network are caught too. It
// rejects every address IsPublic does with refuse, which wraps
// ErrNonPublic (nil lets them through), and addresses in deny's networks
// with a *deniedError. nil means there is nothing to check.
func dialGuard(refuse error, deny *route.Rules) func(network, address string, c syscall.RawConn) error {
	if refuse == nil && deny.Empty() {
		return nil
	}
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		ip := ap.Addr()
		if refuse != nil && !IsPublic(ip) {
			return refuse
		}
		if rule, ok := deny.MatchAddr(ip); ok {
			return &deniedError{addr: ip, rule: rule}
		}
		return nil
	}
}

// PublicOnly is a net.Dialer Control hook that refuses every address
// IsPublic rejects. It vets the address each connection goes to, not a
// name checked once, so a name later pointed at the dialing host or its
// networks (DNS rebinding) is refused too.
var PublicOnly = dialGuard(ErrNonPublic, nil)

// logDialError logs a failed dial of st: as a denial when the deny
// policy refused it, at debug otherwise (not Warn: destinations are
// user browsing data).
func (s *Server) logDialError(st *session.Stream, logger *slog.Logger, msg string, err error) {
	if d, ok := errors.AsType[*deniedError](err); ok {
		s.logDenied(st, d.rule, d.addr)
		return
	}
	logger.Debug(msg, "err", err)
}

// logDenied logs a stream the deny policy refused, for the operator to
// see who hit which rule. The info line carries the user (s.logger's),
// the rule, and the target only when it is a name; addresses, given as
// the target or resolved from it (addr), go to debug only: destinations
// are user browsing data, and CONTRIBUTING.md keeps IPs out of info.
func (s *Server) logDenied(st *session.Stream, rule string, addr netip.Addr) {
	logger := s.logger.With("stream", st.ID())
	t := st.Target()
	if _, err := netip.ParseAddr(strings.TrimRight(t.Host, ".")); t.IP == nil && err != nil {
		logger.Info("stream denied by policy", "rule", rule, "target", t.String())
	} else {
		logger.Info("stream denied by policy", "rule", rule)
	}
	if addr.IsValid() {
		logger.Debug("denied stream destination", "target", t.String(), "addr", addr)
	} else {
		logger.Debug("denied stream destination", "target", t.String())
	}
}

// nonPublic lists address space outside the public internet that the
// netip predicates leave in, and the IPv6 ranges that carry an IPv4
// address a gateway would reach for the dialer, unvetted: IPv4-compatible
// addresses, local-use NAT64, Teredo and 6to4.
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved, and broadcast
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"),
}

// nat64 is the well-known NAT64 prefix, which an IPv6-only host dials
// IPv4 addresses through; the address it reaches is its last 32 bits.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// IsPublic reports whether ip is a globally routable unicast address. A
// NAT64 address is as public as the IPv4 address it reaches.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	if nat64.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
