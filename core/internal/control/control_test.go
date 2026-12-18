package control

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
)

type fakeHandler struct {
	digest  string
	fields  []string
	removed string
	err     error
}

func (f *fakeHandler) Hello(_ context.Context, req HelloRequest) (Hello, error) {
	f.digest, f.fields = req.NodesDigest, req.Fields
	return Hello{
		State:       "full",
		Nodes:       []config.ClientNode{{ID: "n1", Name: "de-1"}},
		NodesDigest: "abc",
		Load:        map[string]int{"n1": 3},
	}, f.err
}

func (f *fakeHandler) Devices(context.Context) ([]DeviceInfo, error) {
	return []DeviceInfo{{ID: "d1", Name: "phone", LastSeen: 42, Current: true}}, f.err
}

func (f *fakeHandler) RemoveDevice(_ context.Context, id string) error {
	f.removed = id
	return f.err
}

// client wires a Client to Serve over net.Pipe, one pipe per call.
func client(h Handler) *Client {
	return &Client{Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		go func() { _ = Serve(ctx, b, h) }()
		return a, nil
	}}
}

func TestRoundTrips(t *testing.T) {
	ctx := context.Background()
	h := &fakeHandler{}
	c := client(h)

	hello, err := c.Hello(ctx, "old")
	if err != nil || h.digest != "old" || !slices.Contains(h.fields, FieldCountry) || hello.State != "full" || hello.NodesDigest != "abc" ||
		len(hello.Nodes) != 1 || hello.Nodes[0].ID != "n1" || hello.Load["n1"] != 3 {
		t.Fatalf("hello = %+v, %v (digest %q)", hello, err, h.digest)
	}
	devs, err := c.Devices(ctx)
	if err != nil || len(devs) != 1 || devs[0] != (DeviceInfo{ID: "d1", Name: "phone", LastSeen: 42, Current: true}) {
		t.Fatalf("devices = %+v, %v", devs, err)
	}
	if err := c.RemoveDevice(ctx, "d1"); err != nil || h.removed != "d1" {
		t.Fatalf("remove: %v (removed %q)", err, h.removed)
	}
}

// A handler's own failure reaches the peer as "internal error" only; Serve
// returns it whole, for the node's log.
func TestHandlerFailureStaysOnTheNode(t *testing.T) {
	a, b := net.Pipe()
	served := make(chan error, 1)
	go func() {
		served <- Serve(context.Background(), b, &fakeHandler{err: errors.New("store: disk I/O error at /var/lib/veil")})
	}()
	go func() { _, _ = a.Write([]byte(`{"op":"devices"}` + "\n")) }()
	out, _ := io.ReadAll(a)
	if got := strings.TrimSpace(string(out)); got != `{"error":"internal error"}` {
		t.Errorf("the peer got %q", got)
	}
	if err := <-served; !errors.Is(err, ErrInternal) || !strings.Contains(err.Error(), "disk I/O error") {
		t.Errorf("Serve = %v, want ErrInternal with the handler's error", err)
	}
}

// raw sends request bytes to Serve and returns its answer.
func raw(t *testing.T, request string) string {
	t.Helper()
	a, b := net.Pipe()
	go func() { _ = Serve(context.Background(), b, &fakeHandler{}) }()
	go func() { _, _ = a.Write([]byte(request)) }()
	out, _ := io.ReadAll(a)
	return strings.TrimSpace(string(out))
}

func TestUnknownOp(t *testing.T) {
	if got := raw(t, `{"op":"nope"}`+"\n"); got != `{"error":"unknown op"}` {
		t.Fatalf("got %q", got)
	}
}

func TestOversizedRequestRefused(t *testing.T) {
	big := `{"op":"hello","nodes_digest":"` + strings.Repeat("x", 5000) + `"}` + "\n"
	if got := raw(t, big); got != `{"error":"request too large"}` {
		t.Fatalf("got %q", got)
	}
}

func TestMalformedRequest(t *testing.T) {
	if got := raw(t, "not json\n"); got != `{"error":"bad request"}` {
		t.Fatalf("got %q", got)
	}
}

func TestRemoveDeviceErrorReachesClient(t *testing.T) {
	c := client(&fakeHandler{err: fmt.Errorf("device x: %w", ErrUnknownDevice)})
	if err := c.RemoveDevice(context.Background(), "x"); err == nil || err.Error() != "unknown device" {
		t.Fatalf("err = %v", err)
	}
}

type nilLoad struct{ fakeHandler }

func (*nilLoad) Hello(context.Context, HelloRequest) (Hello, error) {
	return Hello{State: "limited"}, nil
}

func TestNilLoadAnswersEmptyObject(t *testing.T) {
	a, b := net.Pipe()
	go func() { _ = Serve(context.Background(), b, &nilLoad{}) }()
	go func() { _, _ = a.Write([]byte(`{"op":"hello"}` + "\n")) }()
	out, _ := io.ReadAll(a)
	if !strings.Contains(string(out), `"load":{}`) {
		t.Fatalf("got %q", out)
	}
}

func TestServeEndsWhenContextEnds(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = Serve(ctx, b, &fakeHandler{}); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve still waiting for a request after ctx ended")
	}
}

func TestServeTimesOutSilentPeer(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	// net.Pipe supports deadlines; the server must give up on its own.
	defer func(d time.Duration) { readTimeout = d }(readTimeout)
	readTimeout = 50 * time.Millisecond
	done := make(chan struct{})
	go func() { _ = Serve(context.Background(), b, &fakeHandler{}); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve held by a peer that never sends a newline")
	}
}

// A peer that never answers holds a request only until its ctx ends, and
// the error says no answer came.
func TestCallEndsWithContext(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	go func() { _, _ = io.Copy(io.Discard, b) }()
	c := &Client{Open: func(context.Context) (io.ReadWriteCloser, error) { return a, nil }}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Devices(ctx); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("err = %v, want ErrNoAnswer", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the request outlived its ctx")
	}
}

// A stream closed before the answer is ErrNoAnswer; an answer that is an
// error is not.
func TestClosedStreamIsNoAnswer(t *testing.T) {
	closing := &Client{Open: func(context.Context) (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		go func() {
			_, _ = bufio.NewReader(b).ReadBytes('\n')
			_ = b.Close()
		}()
		return a, nil
	}}
	if err := closing.RemoveDevice(context.Background(), "x"); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("closed stream: %v, want ErrNoAnswer", err)
	}
	refused := client(&fakeHandler{err: ErrUnknownDevice})
	if err := refused.RemoveDevice(context.Background(), "x"); err == nil || errors.Is(err, ErrNoAnswer) {
		t.Fatalf("error answer: %v, want an error that is not ErrNoAnswer", err)
	}
}

// The digest is the protocol's: an empty list hashes "[]", and any change
// to a node changes it.
func TestNodesDigest(t *testing.T) {
	if got := NodesDigest([]config.ClientNode{}); got != "4f53cda18c2baa0c" {
		t.Errorf("empty list digest %q, want the first 8 bytes of SHA-256 over []", got)
	}
	nodes := func() []config.ClientNode {
		return []config.ClientNode{{ID: "n1", ServerStaticKeyB64: "a2V5",
			Servers: []config.ClientServer{{Type: config.TransportQUIC, Addr: "nl1.example:18443"}}}}
	}
	a, b := nodes(), nodes()
	if NodesDigest(a) != NodesDigest(b) {
		t.Fatalf("same nodes: %q vs %q", NodesDigest(a), NodesDigest(b))
	}
	b[0].Servers[0].Addr = "nl1.example:18444"
	if NodesDigest(a) == NodesDigest(b) {
		t.Error("a changed addr kept the digest")
	}
}
