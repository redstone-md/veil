// Package panelsync is the contract shared by the panel and its nodes: the
// JSON bodies of the sync API, the join token an operator pastes into a node,
// and the credential a node keeps after joining.
package panelsync

// Sync API endpoints. Poll requests carry
// "Authorization: Bearer <node_id>.<node_secret>".
const (
	JoinPath = "/sync/v1/join"
	PollPath = "/sync/v1/poll"
)

// UserRecord is one user as the panel replicates it to nodes.
type UserRecord struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	PubkeyB64 string `json:"pubkey_b64"`
	Status    string `json:"status"`
	Quota     *int64 `json:"quota_bytes,omitempty"`
	Used      int64  `json:"used_bytes"`
	ExpiresAt *int64 `json:"expires_at,omitempty"` // unix seconds
	// Groups are the IDs of the user's groups; the directory maps each to
	// the nodes the user may connect through.
	Groups []string `json:"groups"`
	// DeviceLimit is the user's effective device limit, 0 = unlimited.
	DeviceLimit int `json:"device_limit"`
	// Devices are the IDs (hex) of the user's accepted devices.
	Devices []string `json:"devices"`
}

// Transport is one way clients can reach a node.
type Transport struct {
	Type string `json:"type"`
	Addr string `json:"addr"`
	SNI  string `json:"sni,omitempty"`
	Path string `json:"path,omitempty"`
}

// NodeInfo is the node's self-description, sent with every poll.
type NodeInfo struct {
	Version         string      `json:"version"`
	UptimeS         int64       `json:"uptime_s"`
	Sessions        int         `json:"sessions"`
	PublicHost      string      `json:"public_host,omitempty"`
	StaticPubkeyB64 string      `json:"static_pubkey_b64"`
	Transports      []Transport `json:"transports"`
	// Capabilities lists what the node can do on the panel's command
	// (Cap*); protocol 2 and later.
	Capabilities []string `json:"capabilities,omitempty"`
	// Draining is set while the node refuses new sessions.
	Draining bool `json:"draining,omitempty"`
}

// PollRequest is a node's periodic check-in.
type PollRequest struct {
	Revision int64            `json:"revision"`
	Seq      int64            `json:"seq,omitempty"` // 0 = no usage in this request
	Usage    map[string]int64 `json:"usage,omitempty"`
	Info     NodeInfo         `json:"info"`
	// Devices the node saw connect since its last poll, and the devices it
	// removed, for its own group's users only.
	Devices        []DeviceSeen `json:"devices,omitempty"`
	RemovedDevices []DeviceRef  `json:"removed_devices,omitempty"`
	// DirectoryDigest is the digest of the directory the node holds; the
	// panel resends the directory only when its own digest differs.
	DirectoryDigest string `json:"directory_digest,omitempty"`

	// Protocol is the node's sync protocol version; 0 is version 1.
	Protocol int `json:"protocol,omitempty"`
	// Profile is the profile the node runs (protocol 2).
	Profile *ProfileStatus `json:"profile,omitempty"`
	// Results answer the commands the node ran since its last poll
	// (protocol 2).
	Results []CommandResult `json:"results,omitempty"`
}

// PollResponse carries the changes to the node's group's users since the
// node's revision, the devices the panel refused, and the node directory.
type PollResponse struct {
	AckedSeq   int64        `json:"acked_seq"`
	Revision   int64        `json:"revision"`
	Full       bool         `json:"full"`
	Users      []UserRecord `json:"users"`
	Deleted    []string     `json:"deleted,omitempty"`
	PollAfterS int          `json:"poll_after_s"`
	// RejectedDevices are reported devices that found no free slot under
	// their user's device limit; the node closes their sessions.
	RejectedDevices []DeviceRef `json:"rejected_devices,omitempty"`
	// Directory is sent only when DirectoryDigest differs from the
	// request's.
	Directory       Directory `json:"directory,omitempty"`
	DirectoryDigest string    `json:"directory_digest"`
	// Load maps each node ID to its live sessions.
	Load map[string]int `json:"load"`

	// Protocol is the panel's sync protocol version; 0 is version 1. The
	// fields below are sent only to a node that announced protocol 2.
	Protocol int `json:"protocol,omitempty"`
	// Profile is the profile assigned to the node; nil means none, and the
	// node runs its YAML alone.
	Profile *Profile `json:"profile,omitempty"`
	// Commands are new commands for the node; each is sent once.
	Commands []Command `json:"commands,omitempty"`
}

// JoinRequest exchanges the join token's secret for node credentials.
type JoinRequest struct {
	Secret string `json:"secret"`
}

// JoinResponse is the node's permanent identity on the panel.
type JoinResponse struct {
	NodeID     string `json:"node_id"`
	NodeSecret string `json:"node_secret"`
}

// SeqConflict is the body of a 409 poll answer: the node's usage batch number
// is below what the panel has already accepted, so the node lost its database
// and must renumber above LastSeq.
type SeqConflict struct {
	LastSeq int64 `json:"last_seq"`
}

// DeviceSeen is a device a node saw connect as a user: its stable ID (a hash
// of the platform ID), its display name and when it was seen (unix seconds).
type DeviceSeen struct {
	UserID string `json:"user_id"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	SeenAt int64  `json:"seen_at"`
}

// DeviceRef names one device of one user.
type DeviceRef struct {
	UserID string `json:"user_id"`
	ID     string `json:"id"`
}
