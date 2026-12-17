// Package control implements the control stream: a short request/answer
// exchange a client runs over a typed stream of its session to learn the
// session's state, fetch the node directory and manage its devices.
//
// A control stream carries one request and one answer, each a single JSON
// object ended by '\n'; the server closes the stream after answering. The
// package knows nothing about nodes or users beyond the Handler interface.
// See docs/PROTOCOL.md (control streams).
package control

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
)

// MaxRequestSize caps a request line; larger ones are refused.
const MaxRequestSize = 4096

// readTimeout bounds how long Serve waits for a request line (a variable
// so tests can shorten it).
var readTimeout = 10 * time.Second

// Hello session states.
const (
	StateFull    = "full"
	StateLimited = "limited"
)

// Hello is the answer to a hello request.
type Hello struct {
	// State is StateFull or StateLimited. A limited session carries
	// nothing but control streams; its hello reads StateFull, after a
	// first StateLimited, once the user has a free device slot, which a
	// new session takes.
	State string `json:"state"`
	// Nodes is the client's node directory, present only when the
	// requester's digest differs from NodesDigest.
	Nodes       []config.ClientNode `json:"nodes,omitempty"`
	NodesDigest string              `json:"nodes_digest"`
	// Load maps node IDs to their current load.
	Load map[string]int `json:"load"`
}

// DeviceInfo describes one device of the session's user.
type DeviceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	LastSeen int64  `json:"last_seen"`
	// Current marks the device that sent the request.
	Current bool `json:"current"`
}

// NodesDigest identifies a node list in hello: the hex of the first 8 bytes
// of SHA-256 over its JSON encoding. Clients and nodes compute it each on
// their own, so these bytes are part of the protocol.
func NodesDigest(nodes []config.ClientNode) string {
	b, _ := json.Marshal(nodes) // strings and plain structs cannot fail to marshal
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// FieldCountry names ClientNode.Country in HelloRequest.Fields.
const FieldCountry = "country"

// clientFields are the optional node fields this build's client keeps.
var clientFields = []string{FieldCountry}

// HelloRequest is a hello as the server reads it.
type HelloRequest struct {
	// NodesDigest is the digest of the requester's node list.
	NodesDigest string
	// Fields names the optional node fields the requester keeps. A client
	// that predates a field drops it when decoding, so its digest is over
	// the list without it; the server must leave the field out for it.
	Fields []string
}

// Nodes returns nodes as the requester keeps them: without the optional
// fields it did not announce, so their digest matches the one it computes
// over the list it stored. nodes is not modified.
func (r HelloRequest) Nodes(nodes []config.ClientNode) []config.ClientNode {
	if slices.Contains(r.Fields, FieldCountry) {
		return nodes
	}
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Country = ""
	}
	return out
}

// Handler answers control requests for one session.
type Handler interface {
	Hello(ctx context.Context, req HelloRequest) (Hello, error)
	Devices(ctx context.Context) ([]DeviceInfo, error)
	RemoveDevice(ctx context.Context, id string) error
}

type request struct {
	Op          string   `json:"op"`
	NodesDigest string   `json:"nodes_digest,omitempty"`
	Fields      []string `json:"fields,omitempty"`
	ID          string   `json:"id,omitempty"`
}

type errorAnswer struct {
	Error string `json:"error"`
}

// ErrUnknownDevice: the device to remove is not one of the user's. A
// Handler returns it, wrapped or not, to give the peer this answer.
var ErrUnknownDevice = errors.New("unknown device")

// ErrInternal is the answer to a request the Handler failed for any other
// reason; the peer learns nothing more. Serve returns it wrapping the
// Handler's error, for the node's log.
var ErrInternal = errors.New("internal error")

// Serve reads one request from st, answers it through h and closes st.
func Serve(ctx context.Context, st io.ReadWriteCloser, h Handler) error {
	defer st.Close()

	// A peer that never sends '\n' must not hold this goroutine: end
	// the read when ctx ends or the timeout passes.
	if d, ok := st.(interface{ SetReadDeadline(time.Time) error }); ok {
		_ = d.SetReadDeadline(time.Now().Add(readTimeout))
	}
	stop := context.AfterFunc(ctx, func() { _ = st.Close() })
	defer stop()

	line, err := bufio.NewReader(io.LimitReader(st, MaxRequestSize+1)).ReadBytes('\n')
	if len(line) > MaxRequestSize {
		return writeAnswer(st, errorAnswer{"request too large"})
	}
	if err != nil && (!errors.Is(err, io.EOF) || len(line) == 0) {
		return err
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return writeAnswer(st, errorAnswer{"bad request"})
	}

	var answer any
	switch req.Op {
	case "hello":
		var hello Hello
		hello, err = h.Hello(ctx, HelloRequest{NodesDigest: req.NodesDigest, Fields: req.Fields})
		if hello.Load == nil {
			hello.Load = map[string]int{}
		}
		answer = hello
	case "devices":
		var devs []DeviceInfo
		devs, err = h.Devices(ctx)
		if devs == nil {
			devs = []DeviceInfo{}
		}
		answer = devs
	case "remove_device":
		err = h.RemoveDevice(ctx, req.ID)
		answer = struct{}{}
	default:
		return writeAnswer(st, errorAnswer{"unknown op"})
	}
	switch {
	case errors.Is(err, ErrUnknownDevice):
		return writeAnswer(st, errorAnswer{ErrUnknownDevice.Error()})
	case err != nil:
		return errors.Join(fmt.Errorf("%w: %s: %w", ErrInternal, req.Op, err), writeAnswer(st, errorAnswer{ErrInternal.Error()}))
	}
	return writeAnswer(st, answer)
}

func writeAnswer(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// ErrNoAnswer: the stream ended, or the request's ctx did, before an
// answer arrived. An answer that is itself an error is not one.
var ErrNoAnswer = errors.New("control: no answer")

// Client issues control requests, one stream per request.
type Client struct {
	// Open opens a fresh control stream.
	Open func(ctx context.Context) (io.ReadWriteCloser, error)
}

// Hello reports the digest of the client's node list and returns the
// session state and, when the digest is stale, the current nodes. It
// announces the optional node fields this build keeps (clientFields).
func (c *Client) Hello(ctx context.Context, digest string) (Hello, error) {
	var h Hello
	err := c.call(ctx, request{Op: "hello", NodesDigest: digest, Fields: clientFields}, &h)
	return h, err
}

// Devices lists the devices of the session's user.
func (c *Client) Devices(ctx context.Context) ([]DeviceInfo, error) {
	var devs []DeviceInfo
	err := c.call(ctx, request{Op: "devices"}, &devs)
	return devs, err
}

// RemoveDevice removes a device of the session's user.
func (c *Client) RemoveDevice(ctx context.Context, id string) error {
	return c.call(ctx, request{Op: "remove_device", ID: id}, &struct{}{})
}

// call sends req and decodes the answer into out; an {"error":...}
// answer becomes a Go error. When ctx ends, a stream that can take a read
// deadline stops waiting for the answer.
func (c *Client) call(ctx context.Context, req request, out any) error {
	st, err := c.Open(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if d, ok := st.(interface{ SetReadDeadline(time.Time) error }); ok {
		stop := context.AfterFunc(ctx, func() { _ = d.SetReadDeadline(time.Now()) })
		defer stop()
	}

	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	// The node may read the request and end the stream before Write
	// returns, so a failed write is no proof the request went unread.
	if _, err := st.Write(append(body, '\n')); err != nil {
		return fmt.Errorf("%w: %w", ErrNoAnswer, err)
	}
	line, err := bufio.NewReader(st).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return fmt.Errorf("%w: %w", ErrNoAnswer, err)
	}
	var failure errorAnswer
	if json.Unmarshal(line, &failure) == nil && failure.Error != "" {
		return errors.New(failure.Error)
	}
	return json.Unmarshal(line, out)
}
