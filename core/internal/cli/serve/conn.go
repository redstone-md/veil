package serve

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/auth"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/forward"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/users"
)

// server carries what every accepted connection needs.
type server struct {
	staticKP      crypto.Keypair
	authn         auth.Authenticator
	store         *users.Store
	sessions      *users.Sessions      // live sessions per user, for revocation
	devices       *users.Devices       // device limit state beyond the replica
	directory     *nodesync.Directory  // the panel's node directory, for hello
	upstream      forward.StreamOpener // bridge relay mode; nil = dial targets here
	direct        *route.Rules
	acceptTunnels bool
	allowPrivate  bool
	deny          *route.Rules       // targets this server refuses to dial
	denyPolicy    session.DenyPolicy // deny as configured, advertised to clients
	// current is the configuration the listeners run, the YAML with the
	// node profile applied; the panel learns the transports from it.
	current  *atomic.Pointer[config.ServerConfig]
	draining func() bool // refuse new connections
}

// serveConn dispatches an accepted connection: tunnel-routed ones go
// (still encrypted) to an exit, the rest get a local session.
func (s *server) serveConn(ctx context.Context, conn transport.Conn) {
	if rc, ok := conn.(*routedConn); ok {
		if rc.group != nil {
			tunnelConn(ctx, rc.Conn, rc.group)
			return
		}
		conn = rc.Conn
	}
	s.handleConn(ctx, conn)
}

func (s *server) handleConn(ctx context.Context, conn transport.Conn) {
	staticKP, authn := s.staticKP, s.authn
	defer conn.Close()
	logger := slog.With("peer", conn.RemoteAddr().String())

	// Bound the handshake so a client that connects and stalls can't
	// pin a goroutine (slowloris). Closing the conn unblocks the read.
	hsTimer := time.AfterFunc(handshakeTimeout, func() { _ = conn.Close() })
	established, err := session.HandshakeAsResponder(conn, staticKP, s.denyPolicy)
	hsTimer.Stop()
	if err != nil {
		logger.Warn("handshake failed", "err", err)
		return
	}
	peerB64 := base64.StdEncoding.EncodeToString(established.PeerStatic)
	res, err := authn.Verify(ctx, peerB64)
	if err != nil {
		logger.Warn("auth rejected",
			"client_pubkey_b64", peerB64, "err", err)
		return
	}
	logger = logger.With("user", res.Name)
	if res.UserID != "" {
		logger = logger.With("user_id", res.UserID)
	}
	logger.Info("client authenticated")

	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	adm, err := s.admit(ctx, res, peerB64, established.Device, cancel, logger)
	if err != nil {
		logger.Warn("session refused", "err", err)
		return
	}
	defer adm.remove()
	if adm.limited {
		logger.Info("device limit reached; session limited to control streams", "device", established.Device.HexID())
	}

	secure := session.NewSecureChannel(conn, established)
	sess := session.New(secure, session.Options{Role: session.RoleServer, Logger: logger})

	runErr := make(chan error, 1)
	go func() { runErr <- sess.Run() }()

	fopts := s.forwardOptions(logger, conn.RemoteAddr(), adm)
	_, tunneled := conn.(*tunnelStreamConn)
	fopts.Control = s.control(res.UserID, established.Device, adm.limited, tunneled)
	fwd := forward.NewServer(sess, fopts)
	fwdErr := make(chan error, 1)
	go func() { fwdErr <- fwd.Run(connCtx) }()

	select {
	case err := <-runErr:
		if err != nil {
			logger.Info("session ended", "err", err)
		} else {
			logger.Info("session ended cleanly")
		}
	case err := <-fwdErr:
		if err != nil {
			logger.Info("forward ended", "err", err)
		}
	case <-connCtx.Done(): // cancelled by ctx or by Sessions.Close
	}
	_ = sess.Close()
	if adm.acc != nil {
		flushCtx, fcancel := context.WithTimeout(context.Background(), 5*time.Second)
		adm.acc.FlushFinal(flushCtx)
		fcancel()
	}
}

// forwardOptions configures the forwarding of an admitted session that
// arrived from via.
func (s *server) forwardOptions(logger *slog.Logger, via net.Addr, adm admission) forward.Options {
	fopts := forward.Options{
		Logger:              logger,
		Accountant:          accountantOrNil(adm.acc),
		AllowPrivateTargets: s.allowPrivate,
		Deny:                s.deny,
		Limited:             adm.limited,
	}
	if s.upstream != nil {
		fopts.Upstream = s.upstream
		if !s.direct.Empty() {
			fopts.Direct = func(a frame.Address) bool { _, ok := s.direct.Match(a); return ok }
		}
	}
	if s.acceptTunnels {
		// A bridge forwarded a whole client session: authenticate and
		// serve it exactly like a direct connection.
		fopts.Tunnel = func(ctx context.Context, st *session.Stream) {
			s.handleConn(ctx, &tunnelStreamConn{Stream: st, via: via})
		}
	}
	return fopts
}

// admission is how admit let a session in.
type admission struct {
	acc     *users.Accountant // nil without a user store
	limited bool              // control streams only: the device limit is reached
	remove  func()            // unregisters the session
}

// admit registers a session that authn has verified, so revoking the user
// or removing the device can cut it, then reads the user again. A poll can
// revoke, delete or re-key the user between the auth check and the
// registration, too late to close a session it cannot see yet; checking
// after registering means a change applied before the check refuses the
// session here, and one applied after it closes the registered session; the
// same holds for removing an admitted device. A device seen for the first
// time is left alone by a poll until Admit has decided on it. The device
// limit is checked last, so a refused session leaves no device waiting for
// the panel. A limited session holds no device slot and is registered as
// limited instead.
func (s *server) admit(ctx context.Context, res *auth.Result, peerB64 string, dev *session.Device, cancel context.CancelFunc, logger *slog.Logger) (admission, error) {
	if res.UserID == "" {
		return admission{remove: func() {}}, nil
	}
	remove := s.sessions.Add(res.UserID, dev.HexID(), cancel)
	if s.store == nil {
		return admission{remove: remove}, nil
	}
	u, err := s.store.GetUser(ctx, res.UserID)
	switch {
	case err != nil:
		remove()
		return admission{}, fmt.Errorf("look up user: %w", err)
	case u.Status != users.StatusActive || u.PubkeyB64 != peerB64:
		remove()
		return admission{}, errors.New("user changed during the handshake")
	}
	acc := users.NewAccountant(s.store, u, logger)
	if acc.QuotaExceeded() {
		remove()
		return admission{}, errors.New("user already over quota")
	}
	switch s.devices.Admit(u, dev) {
	case users.AdmitRefused:
		remove()
		return admission{}, errors.New("the user has a device limit and the client sent no device ID")
	case users.AdmitLimited:
		limited := s.sessions.AddLimited(res.UserID, cancel)
		remove()
		return admission{acc: acc, limited: true, remove: limited}, nil
	}
	return admission{acc: acc, remove: remove}, nil
}

// handshakeTimeout bounds the Noise XK handshake per connection.
const handshakeTimeout = 15 * time.Second

// accountantOrNil returns a forward.Accountant only when the
// concrete *users.Accountant is non-nil. Direct passing trips Go's
// typed-nil rule.
func accountantOrNil(a *users.Accountant) forward.Accountant {
	if a == nil {
		return nil
	}
	return a
}
