// Package nodesync connects a node to a panel: Join trades a join token for
// node credentials, and Agent keeps the node's user replica in sync.
package nodesync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// maxBody bounds what is read from a panel response.
const maxBody = 32 << 20

// pinnedClient talks to the panel the credential names, verified by its pin
// when it has one. It never follows a redirect: a 307 would replay the join
// secret or the node's bearer to wherever it points, so the 3xx is returned
// as an answer and fails like any other non-2xx.
func pinnedClient(c panelsync.Credential) *http.Client {
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{TLSClientConfig: c.TLSConfig()},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// statusError is a non-2xx panel answer; Body is its first kilobyte.
type statusError struct {
	Code   int
	Status string
	Body   string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("panel answered %s: %s", e.Status, e.Body)
}

// postJSON sends in as JSON and decodes a 2xx answer into out. Any other
// status becomes an error carrying the panel's message.
func postJSON(ctx context.Context, client *http.Client, url, bearer string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return &statusError{Code: resp.StatusCode, Status: resp.Status, Body: strings.TrimSpace(string(msg))}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out)
}

// Join exchanges the token's one-time secret for this node's permanent
// credential. A nil client is built from the token's URL pin.
func Join(ctx context.Context, token panelsync.JoinToken, client *http.Client) (panelsync.Credential, error) {
	cred := panelsync.Credential{URL: strings.TrimRight(token.URL, "/"), PinSHA256: token.PinSHA256}
	if client == nil {
		client = pinnedClient(cred)
	}
	var res panelsync.JoinResponse
	err := postJSON(ctx, client, cred.URL+panelsync.JoinPath, "", panelsync.JoinRequest{Secret: token.Secret}, &res)
	if se := (*statusError)(nil); errors.As(err, &se) && se.Code == http.StatusNotFound {
		return panelsync.Credential{}, errors.New("join panel: the panel does not know this join token; it was mistyped, replaced by a newer join command, or removed in the panel")
	}
	if err != nil {
		return panelsync.Credential{}, fmt.Errorf("join panel: %w", err)
	}
	if res.NodeID == "" || res.NodeSecret == "" {
		return panelsync.Credential{}, fmt.Errorf("join panel: response lacks node credentials")
	}
	cred.NodeID, cred.NodeSecret = res.NodeID, res.NodeSecret
	return cred, nil
}

// Enroll joins the panel token names and starts the node over as its
// replica (StartReplica), keeping the users held: it is for a first join
// and for joining the same panel again.
func Enroll(ctx context.Context, token panelsync.JoinToken, store *users.Store, path string) (panelsync.Credential, error) {
	return enroll(ctx, token, store, path, KeepHeldUsers)
}

// Move is Enroll for a node leaving its panel for another: the old panel's
// users are dropped, so they are not admitted while the new panel has not
// answered.
func Move(ctx context.Context, token panelsync.JoinToken, store *users.Store, path string) (panelsync.Credential, error) {
	return enroll(ctx, token, store, path, DropHeldUsers)
}

func enroll(ctx context.Context, token panelsync.JoinToken, store *users.Store, path string, held HeldUsers) (panelsync.Credential, error) {
	cred, err := Join(ctx, token, nil)
	if err != nil {
		return panelsync.Credential{}, err
	}
	if err := StartReplica(ctx, cred, store, path, held); err != nil {
		return panelsync.Credential{}, err
	}
	return cred, nil
}

// HeldUsers is what StartReplica does with the users a node holds.
type HeldUsers int

const (
	// KeepHeldUsers serves them until the panel's first snapshot replaces
	// them: they are this panel's, or there are none.
	KeepHeldUsers HeldUsers = iota
	// DropHeldUsers drops them at once: they are another panel's.
	DropHeldUsers
)

// StartReplica makes the node the replica of the panel cred was issued by:
// it starts store over so the first poll fetches a full snapshot, doing
// with the users held as held says, and saves cred at path. The store is
// reset before the credential is saved, so a crash between the two never
// leaves a new credential paired with the old panel's revision.
func StartReplica(ctx context.Context, cred panelsync.Credential, store *users.Store, path string, held HeldUsers) error {
	reset := store.BeginReplica
	if held == DropHeldUsers {
		reset = store.SwitchReplica
	}
	if err := reset(ctx); err != nil {
		return err
	}
	if err := cred.Save(path); err != nil {
		return fmt.Errorf("save panel credential: %w", err)
	}
	return nil
}

// ClientVia is the client an Agent uses for cred when the panel is reached at
// addr whatever host cred.URL names, still verified by cred's pin or name. A
// panel in the node's own process is dialled over loopback: its public
// address may not route back to the host it runs on.
func ClientVia(cred panelsync.Credential, addr string) *http.Client {
	c := pinnedClient(cred)
	var d net.Dialer
	c.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return d.DialContext(ctx, network, addr)
	}
	return c
}
