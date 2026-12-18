// Package config defines the configuration shape for the veil binary
// and provides parsing helpers for both server and client modes.
//
// The schema is intentionally small in the pre-alpha; it will grow
// alongside the protocol implementation.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/redstone-md/veil/core/internal/route"
)

// TransportType names a wire-level transport adapter. Values match
// the strings used in YAML configuration.
type TransportType string

const (
	TransportQUIC    TransportType = "quic"
	TransportWSS     TransportType = "wss"
	TransportReality TransportType = "reality"
	TransportMASQUE  TransportType = "masque" // not yet implemented; see ADR-0003
)

// ServerTransport configures one wire-level listener on the server.
type ServerTransport struct {
	// Type is the transport adapter to bind ("quic", "wss", ...).
	Type TransportType `yaml:"type"`

	// Listen is the host:port the adapter binds to. When the
	// adapter should bind several addresses (multi-IP / multi-port
	// deployments), use Listens instead.
	Listen string `yaml:"listen"`

	// Listens, when non-empty, makes the adapter bind ALL listed
	// addresses. The Listen field above is ignored when Listens
	// is populated. Each address gets its own underlying listener;
	// from the rest of the stack's perspective they look like
	// distinct transport entries with identical configuration.
	Listens []string `yaml:"listens"`

	// CertFile and KeyFile are the TLS certificate and private key
	// for transports that terminate TLS (WSS, Reality fallback). When
	// empty for a TLS-terminating transport, an in-memory self-signed
	// certificate is generated at startup; this is appropriate for
	// testing but not for production.
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`

	// Path is the HTTP path the WSS adapter accepts upgrades on.
	// Defaults to "/" when empty.
	Path string `yaml:"path"`

	// TargetSNI is the host name the Reality adapter impersonates.
	// Required for type=reality. Both peers MUST agree.
	TargetSNI string `yaml:"target_sni"`

	// TargetAddr is the host:port Reality splices unauthorised
	// (probe) traffic to. Defaults to "<TargetSNI>:443" when empty.
	TargetAddr string `yaml:"target_addr"`

	// Domain is the public host name this transport is reachable
	// at. When set together with a server-level ACME config, the
	// transport's TLS certificate is provisioned automatically via
	// Let's Encrypt instead of falling back to a self-signed cert.
	Domain string `yaml:"domain"`

	// Tunnel makes this listener a blind bridge entry (docs/BRIDGES.md):
	// client connections are forwarded, still encrypted end to end,
	// as tunnel streams over the multiplexed upstream sessions, and
	// the exit authenticates the user. For type=reality the listener
	// additionally keeps accepting clients of this server's own key
	// (handled locally), and routes each tunnel client to the exit
	// whose key it authenticated against. Requires upstreams.
	Tunnel bool `yaml:"tunnel"`

	// PublicTargetOnly makes Reality splice probes to public addresses
	// only, vetting every connection rather than the target name once.
	// Set on the listeners a panel profile supplies (nodeprofile.Apply),
	// whose target the node's operator did not choose; never read from
	// YAML.
	PublicTargetOnly bool `yaml:"-"`
}

// Addrs lists the addresses the transport binds: Listens, or Listen when
// Listens is empty.
func (t ServerTransport) Addrs() []string {
	if len(t.Listens) > 0 {
		return t.Listens
	}
	return []string{t.Listen}
}

// UpstreamConfig is one exit server a bridge forwards to.
type UpstreamConfig struct {
	// Name labels the upstream in logs and metrics.
	Name string `yaml:"name"`
	// Link is a veil:// share link for this bridge, minted on the exit
	// with `veil user show-config` (embed the key with --client-key-b64).
	// Alternatively give the client fields inline (servers,
	// server_static_key_b64, static_key_path / static_key_inline_b64).
	Link string `yaml:"link"`
	// Connections is how many parallel multiplexed sessions to keep
	// to this exit (default 2). Every user flow becomes a stream on
	// one of them.
	Connections int `yaml:"connections"`

	ClientConfig `yaml:",inline"`
}

// RoutingConfig controls where a relay bridge sends terminated flows.
type RoutingConfig struct {
	// Strategy picks among upstreams: "least-rtt" (default),
	// "failover" or "round-robin".
	Strategy string `yaml:"strategy"`

	// DirectRules pick the targets dialed from the bridge instead of
	// an exit.
	DirectRules `yaml:",inline"`
}

// DirectRules lists targets this host dials itself instead of sending
// them on: past the exit on a relay bridge, past the tunnel on a
// client.
type DirectRules struct {
	// DirectDomains are domain suffixes ("ru", "yandex.net") or
	// presets ("preset:ru").
	DirectDomains []string `yaml:"direct_domains"`
	// DirectCIDRs are IP networks, bare addresses or presets.
	DirectCIDRs []string `yaml:"direct_cidrs"`
}

// Rules compiles the lists; an unknown preset or a malformed network
// is an error.
func (d DirectRules) Rules() (*route.Rules, error) {
	return route.New(d.DirectDomains, d.DirectCIDRs)
}

// ACMEConfig drives the embedded Let's Encrypt client.
type ACMEConfig struct {
	// Email is the contact address registered with the ACME CA.
	// Required to activate ACME.
	Email string `yaml:"email"`

	// CacheDir is the directory certmagic writes private keys
	// and issued certs to. Defaults to "/var/lib/veil/acme" when
	// empty.
	CacheDir string `yaml:"cache_dir"`

	// Staging routes ACME requests to Let's Encrypt's staging
	// endpoint instead of production. Use during development.
	Staging bool `yaml:"staging"`
}

// Enabled reports whether ACME is sufficiently configured to
// attempt certificate provisioning.
func (c *ACMEConfig) Enabled() bool { return c.Email != "" }

// ServerConfig describes a server deployment.
type ServerConfig struct {
	// Transports lists every wire-level adapter the server should
	// bind. A typical Phase 2 deployment exposes both QUIC and WSS
	// so clients can fall back if UDP is filtered.
	Transports []ServerTransport `yaml:"transports"`

	// ACME, when populated, enables Let's Encrypt certificate
	// auto-provisioning for any TLS-terminating transport that
	// declares a domain but no explicit cert/key file pair.
	ACME ACMEConfig `yaml:"acme"`

	// StaticKeyPath is the filesystem path holding the server's
	// long-term Noise XK static keypair. The file is created on
	// first run if absent.
	StaticKeyPath string `yaml:"static_key_path"`

	// AuthorizedKeysPath is the legacy authentication source: a
	// flat file with one base64-encoded client public key per line.
	// New deployments should use UserDBPath instead; this field
	// remains supported as a fallback for existing setups and as
	// the simplest possible single-file deployment.
	AuthorizedKeysPath string `yaml:"authorized_keys_path"`

	// UserDBPath is the SQLite-backed user store. When set, it
	// supersedes AuthorizedKeysPath: clients are authenticated
	// against the database, quotas are enforced, and the admin
	// HTTP API operates on the same store. With --panel and no
	// AuthorizedKeysPath it defaults to users.db beside StaticKeyPath.
	UserDBPath string `yaml:"user_db_path"`

	// Upstreams turns this server into a bridge: flows of locally
	// terminated sessions travel on to these exits over a few
	// multiplexed sessions ("relay" mode), and transports marked
	// tunnel forward whole client sessions to them ("tunnel" mode).
	Upstreams []UpstreamConfig `yaml:"upstreams"`

	// Routing applies to relay mode (see RoutingConfig).
	Routing RoutingConfig `yaml:"routing"`

	// AcceptTunnels lets authenticated peers (bridges) open tunnel
	// streams carrying other clients' sessions, which this server then
	// authenticates as usual. Default true.
	AcceptTunnels *bool `yaml:"accept_tunnels"`

	// AllowPrivateTargets lets clients reach loopback / private /
	// link-local addresses from this server. Default false.
	AllowPrivateTargets bool `yaml:"allow_private_targets"`

	// DenyDomains are domain suffixes this server refuses to dial
	// (e.g. "preset:ru", "ru", "yandex.net"), so the exit's IP never
	// reaches them. Empty = off.
	DenyDomains []string `yaml:"deny_domains"`

	// DenyCIDRs are networks this server refuses to dial (e.g.
	// "preset:ru", "77.88.0.0/18"), checked on every address a target
	// resolves to, so names on any TLD pointing there are refused too.
	// Empty = off.
	DenyCIDRs []string `yaml:"deny_cidrs"`

	// PanelCredentialPath is where this node keeps the credential it got
	// by joining a panel (`veil serve --join`, or the panel it runs with
	// --panel). When the file exists the node syncs its users from that
	// panel. Requires UserDBPath. With --panel it defaults to panel.json
	// beside StaticKeyPath.
	PanelCredentialPath string `yaml:"panel_credential_path"`

	// PublicHost is the host clients reach this server at; it replaces a
	// wildcard listen host in the addresses advertised to a panel. With
	// --panel it defaults to a transport's Domain.
	PublicHost string `yaml:"public_host"`
}

// ServerEndpoint is one address a transport listener can be reached at.
type ServerEndpoint struct {
	Type TransportType
	Addr string
	SNI  string
	Path string
}

// Endpoints lists every listener of every transport, with a wildcard
// listen host swapped for publicHost when one is given, so share links
// need no hand-editing.
func (c *ServerConfig) Endpoints(publicHost string) []ServerEndpoint {
	var eps []ServerEndpoint
	for _, t := range c.Transports {
		for _, l := range t.Addrs() {
			eps = append(eps, ServerEndpoint{
				Type: t.Type,
				Addr: withPublicHost(l, publicHost),
				SNI:  t.TargetSNI,
				Path: t.Path,
			})
		}
	}
	return eps
}

// withPublicHost swaps a wildcard listen ("0.0.0.0:443" / ":443") for
// publicHost.
func withPublicHost(listen, publicHost string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	if (host == "" || host == "0.0.0.0" || host == "::") && publicHost != "" {
		return net.JoinHostPort(publicHost, port)
	}
	return listen
}

// TunnelsAccepted reports the effective accept_tunnels value.
func (c *ServerConfig) TunnelsAccepted() bool { return c.AcceptTunnels == nil || *c.AcceptTunnels }

// ClientServer describes one reachable Veil server endpoint a client
// may connect through. A client config can list several; the dialer
// tries them in order with fall-back semantics.
type ClientServer struct {
	// Type is the transport adapter to use ("quic", "wss", ...).
	Type TransportType `yaml:"type"`

	// Addr is the network address of the endpoint (host:port).
	Addr string `yaml:"addr"`

	// SNI overrides the TLS Server Name Indication for TLS-based
	// transports. When empty, the dialer uses Addr's host part. A
	// value other than the real server hostname is meaningful only
	// for Reality / CDN-fronted deployments where the certificate
	// chain need not match.
	SNI string `yaml:"sni"`

	// Insecure disables the client's TLS certificate verification
	// for this endpoint. Defaults to true while we do not yet have
	// a Reality-style identity-pinning story; the Noise XK layer is
	// the real authentication anchor in either case.
	Insecure *bool `yaml:"insecure"`

	// Path is the URL path to upgrade against (WSS only). Must
	// match the server's configured path. Defaults to "/".
	Path string `yaml:"path"`

	// Fingerprint selects a uTLS browser ClientHello preset for
	// TCP-based transports (WSS, Reality). Recognised values:
	//   "" or "chrome"   – current Chrome (default)
	//   "edge"           – alias of "chrome" (Edge sends Chrome's hello)
	//   "firefox"        – current Firefox
	//   "safari"         – current Safari
	//   "ios"            – iOS 14 (stale; uTLS has no newer iOS preset)
	//   "android11"      – OkHttp on Android 11
	//   "rotate"         – Reality only: a random current Chrome /
	//                      Firefox / Safari hello per connection
	//   "random"         – HelloRandomizedALPN (not for Reality)
	//   "off"            – disable uTLS, use stdlib crypto/tls
	Fingerprint string `yaml:"fingerprint"`
}

// InsecureSkipVerify reports whether TLS certificate verification is
// disabled. Returns true when Insecure is unset, matching the
// pre-alpha default.
func (s *ClientServer) InsecureSkipVerify() bool {
	if s.Insecure == nil {
		return true
	}
	return *s.Insecure
}

// ClientConfig describes a client connecting to one or more servers.
type ClientConfig struct {
	// Servers lists every reachable server endpoint, in preference
	// order. The client starts them one after another, a short delay
	// apart (see transport.FallbackDialer), and the first endpoint
	// that completes a handshake wins. One that connected and then
	// went silent is tried only after the others fail, until a
	// session stays up.
	Servers []ClientServer `yaml:"servers"`

	// Nodes lists the nodes of a multi-node link, each with its own
	// endpoints and key. A config uses either Servers or Nodes.
	Nodes []ClientNode `yaml:"nodes"`

	// ServerStaticKeyB64 is the server's known long-term Noise XK
	// public key, base64-encoded. This is the authentication anchor;
	// changing it changes the server's identity.
	ServerStaticKeyB64 string `yaml:"server_static_key_b64"`

	// StaticKeyPath is the path to the client's own Noise XK static
	// keypair. Created on first run if absent.
	StaticKeyPath string `yaml:"static_key_path"`

	// StaticKeyInlineB64, when set, supersedes StaticKeyPath and
	// carries the client's Noise XK private key inline as a base64
	// string. The matching public key is derived on the fly via
	// X25519. The intended use is one-shot share links emitted by
	// `veil user show-config --client-key-b64 ...` so end users get
	// a single string that fully provisions a client without an
	// extra key-file step.
	StaticKeyInlineB64 string `yaml:"static_key_inline_b64"`

	// SOCKS5Listen is the host:port the local SOCKS5 proxy binds to.
	// Defaults to "127.0.0.1:1080" when empty.
	SOCKS5Listen string `yaml:"socks5_listen"`

	// Decoy controls the optional cover-traffic generator.
	Decoy DecoyConfig `yaml:"decoy"`

	// Routing sends matching targets around the tunnel, dialed from
	// the user's own address. It is the user's local choice, so
	// veil:// share links never carry it.
	Routing DirectRules `yaml:"routing,omitempty" json:",omitzero"`

	// Mimicry selects an outbound traffic-shape profile applied to
	// every STREAM_DATA frame. Recognised values mirror the
	// constants in internal/dpi/mimicry: "" (off), "browse",
	// "video", "messaging", "search". Empty leaves the wire shape
	// raw — fastest, but easiest to classify.
	Mimicry string `yaml:"mimicry"`
}

// DecoyConfig configures the cover-traffic generator. Defaults are
// chosen to be cheap and safe; users opt in to higher intensity.
type DecoyConfig struct {
	// Enabled turns the engine on or off. Disabled by default for
	// the pre-alpha.
	Enabled bool `yaml:"enabled"`

	// Region narrows the SNI pool. Empty means "global".
	Region string `yaml:"region"`

	// Concurrency caps how many simultaneous decoy requests run.
	Concurrency int `yaml:"concurrency"`

	// IntervalMS is the mean interval (milliseconds) between
	// decoy requests. The actual interval is randomised around
	// this value to avoid a periodic signal.
	IntervalMS int `yaml:"interval_ms"`

	// ShardSize, when >0, restricts this client to that many SNI
	// pool entries selected deterministically from the local key
	// fingerprint. Smaller shards make per-user patterns more
	// distinct.
	ShardSize int `yaml:"shard_size"`

	// Fingerprint selects the uTLS browser preset for cover
	// requests. Empty defaults to "chrome".
	Fingerprint string `yaml:"fingerprint"`
}

// Validate returns an error if the server configuration is incomplete.
func (c *ServerConfig) Validate() error {
	if len(c.Transports) == 0 {
		return errors.New("server.transports must not be empty")
	}
	for i, t := range c.Transports {
		if t.Type == "" {
			return fmt.Errorf("server.transports[%d].type is required", i)
		}
		if t.Listen == "" && len(t.Listens) == 0 {
			return fmt.Errorf("server.transports[%d]: listen or listens is required", i)
		}
	}
	if c.StaticKeyPath == "" {
		return errors.New("server.static_key_path is required")
	}
	if c.AuthorizedKeysPath == "" && c.UserDBPath == "" {
		return errors.New("server.user_db_path or server.authorized_keys_path is required")
	}
	names := map[string]bool{}
	for i, u := range c.Upstreams {
		if u.Name == "" {
			return fmt.Errorf("server.upstreams[%d].name is required", i)
		}
		if names[u.Name] {
			return fmt.Errorf("server.upstreams: duplicate name %q", u.Name)
		}
		names[u.Name] = true
		if u.Link == "" && len(u.Servers) == 0 {
			return fmt.Errorf("server.upstreams[%s]: link or servers is required", u.Name)
		}
	}
	for i, t := range c.Transports {
		if t.Tunnel && len(c.Upstreams) == 0 {
			return fmt.Errorf("server.transports[%d]: tunnel requires upstreams", i)
		}
	}
	switch c.Routing.Strategy {
	case "", "least-rtt", "failover", "round-robin":
	default:
		return fmt.Errorf("server.routing.strategy %q: want least-rtt, failover or round-robin", c.Routing.Strategy)
	}
	return nil
}

// validateNode checks that a node, named by path in errors, has servers,
// each with a type and an address, and a key.
func validateNode(path string, n ClientNode) error {
	if len(n.Servers) == 0 {
		return fmt.Errorf("%s.servers must not be empty", path)
	}
	for i, s := range n.Servers {
		if s.Type == "" {
			return fmt.Errorf("%s.servers[%d].type is required", path, i)
		}
		if s.Addr == "" {
			return fmt.Errorf("%s.servers[%d].addr is required", path, i)
		}
	}
	if n.ServerStaticKeyB64 == "" {
		return fmt.Errorf("%s.server_static_key_b64 is required", path)
	}
	return nil
}

// Validate returns an error if the client configuration is incomplete.
func (c *ClientConfig) Validate() error {
	if len(c.Nodes) > 0 && (len(c.Servers) > 0 || c.ServerStaticKeyB64 != "") {
		return errors.New("client: use nodes or servers, not both")
	}
	for i, n := range c.NodeList() {
		path := "client"
		if len(c.Nodes) > 0 {
			path = fmt.Sprintf("client.nodes[%d]", i)
		}
		if err := validateNode(path, n); err != nil {
			return err
		}
	}
	if c.StaticKeyPath == "" && c.StaticKeyInlineB64 == "" {
		return errors.New("client.static_key_path or client.static_key_inline_b64 is required")
	}
	if _, err := c.Routing.Rules(); err != nil {
		return fmt.Errorf("client.routing: %w", err)
	}
	return nil
}

// LoadServer reads and validates a server configuration from path.
func LoadServer(path string) (*ServerConfig, error) {
	return loadServer(path, func(*ServerConfig) {})
}

// LoadPanelServer is LoadServer for a server that runs a panel in its own
// process (`veil serve --panel`), which needs less spelled out: see
// panelDefaults.
func LoadPanelServer(path string) (*ServerConfig, error) {
	return loadServer(path, (*ServerConfig).panelDefaults)
}

// panelDefaults fills what a server running its own panel can work out: the
// user database and the panel credential live beside the static key, with
// the server's other state, and the host clients reach is a transport's
// domain. A server that authenticates against authorized_keys_path gets no
// user database: its keys do not move into a panel, so swapping them for an
// empty database is left to the operator.
func (c *ServerConfig) panelDefaults() {
	if c.StaticKeyPath != "" {
		dir := filepath.Dir(c.StaticKeyPath)
		if c.UserDBPath == "" && c.AuthorizedKeysPath == "" {
			c.UserDBPath = filepath.Join(dir, "users.db")
		}
		if c.PanelCredentialPath == "" {
			c.PanelCredentialPath = filepath.Join(dir, "panel.json")
		}
	}
	for _, t := range c.Transports {
		if c.PublicHost == "" {
			c.PublicHost = t.Domain
		}
	}
}

// loadServer reads the configuration at path, lets defaults fill it, and
// validates the result.
func loadServer(path string, defaults func(*ServerConfig)) (*ServerConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg ServerConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	defaults(&cfg)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// LoadClient reads and validates a client configuration from path.
func LoadClient(path string) (*ClientConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg ClientConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}
