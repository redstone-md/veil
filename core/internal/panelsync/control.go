package panelsync

import "github.com/redstone-md/veil/core/internal/nodeprofile"

// Protocol is the sync protocol version this build speaks. Version 1 is
// users, devices, usage and the directory. Version 2 adds node profiles and
// node commands; its fields are additive, so each side ignores what it does
// not know and falls back to version 1 when the other side sends no
// version. A node announces 2 in PollRequest.Protocol, and only then does
// the panel send it a profile and commands; a panel announces 2 in
// PollResponse.Protocol, and only then does a node read a missing profile
// as "none assigned".
const Protocol = 2

// The capabilities a node lists in NodeInfo.Capabilities.
const (
	CapProfile = "profile" // applies node profiles
	CapRestart = "restart" // restarts its own process
	CapUpdate  = "update"  // installs the latest release and restarts
	CapLogs    = "logs"    // returns its recent log
	CapDrain   = "drain"   // stops taking new sessions on drain, resumes on undrain
)

// The kinds of command a panel queues for a node.
const (
	CommandRestart = "restart"
	CommandUpdate  = "update"
	CommandLogs    = "logs"
	CommandDrain   = "drain"
	CommandUndrain = "undrain"
)

// CommandKinds lists every command kind.
var CommandKinds = []string{CommandRestart, CommandUpdate, CommandLogs, CommandDrain, CommandUndrain}

// CommandCapability is the capability a node needs to run a command kind.
func CommandCapability(kind string) string {
	if kind == CommandUndrain {
		return CapDrain
	}
	return kind
}

// The outcome of a command a node ran.
const (
	ResultOK          = "ok"
	ResultFailed      = "failed"
	ResultUnsupported = "unsupported"
)

// Profile is the node profile the panel assigns a node: its ID, its
// revision, which grows with every change, and its settings.
type Profile struct {
	ID       string               `json:"id"`
	Revision int64                `json:"revision"`
	Settings nodeprofile.Settings `json:"settings"`
}

// ProfileStatus is what a node runs: the profile ID and revision it last
// applied ("" and 0 for its own YAML alone), or the one it could not apply
// with Error saying why. A failed profile revision is not retried; the node
// keeps its YAML until the panel sends another revision.
type ProfileStatus struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Error    string `json:"error,omitempty"`
}

// Command is one action the panel asks a node to take. Lines is the number
// of log lines a logs command wants.
type Command struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Lines int    `json:"lines,omitempty"`
}

// CommandResult is a node's answer to a command, sent with its next poll.
type CommandResult struct {
	ID     string `json:"id"`
	Status string `json:"status"` // ResultOK, ResultFailed or ResultUnsupported
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}
