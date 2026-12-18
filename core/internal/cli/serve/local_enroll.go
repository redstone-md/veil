package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/panel"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// localTokenTTL bounds the join token enrollLocal issues and redeems at once.
const localTokenTTL = time.Minute

// enrollLocal joins the node to the panel p running in this process and
// returns the credential it then polls with. A saved credential the panel
// still accepts is kept, so restarts add no node; its URL and pin follow
// the panel's current ones. Otherwise the node joins as a remote node does,
// through a join token, except that the token is issued and redeemed in p's
// store, so no one copies it: a first start, a lost panel database and a
// node removed in the panel all end with one fresh node in the default group.
// A server that managed its own users hands them to the panel first.
func enrollLocal(ctx context.Context, p *panel.Panel, us *users.Store, path, name string) (panelsync.Credential, error) {
	cred, err := panelsync.LoadCredential(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return panelsync.Credential{}, fmt.Errorf("load panel credential: %w", err)
	default:
		_, err := p.Store.AuthNode(ctx, cred.NodeID, cred.NodeSecret)
		if err == nil {
			return keepLocal(cred, p, path)
		}
		if !errors.Is(err, store.ErrBadCredentials) {
			return panelsync.Credential{}, err
		}
		// The credential is another panel's, or this panel no longer knows
		// the node: it joins again below.
	}

	defaults, err := p.Store.GetDefaults(ctx)
	if err != nil {
		return panelsync.Credential{}, err
	}
	// A replica's users may be another panel's: they are dropped. A server's
	// own users move into the panel, in the group the node joins, and are
	// kept.
	held := nodesync.DropHeldUsers
	if !us.Replica() {
		if err := importOwnUsers(ctx, p.Store, us, defaults.GroupID); err != nil {
			return panelsync.Credential{}, err
		}
		held = nodesync.KeepHeldUsers
	}
	now := time.Now()
	secret, err := p.Store.CreateJoinToken(ctx, name, defaults.GroupID, localTokenTTL, now)
	if err != nil {
		return panelsync.Credential{}, err
	}
	node, nodeSecret, err := p.Store.RedeemJoinToken(ctx, secret, now)
	if err != nil {
		return panelsync.Credential{}, err
	}
	cred = panelsync.Credential{URL: p.PublicURL, PinSHA256: p.PinSHA256, NodeID: node.ID, NodeSecret: nodeSecret}
	if err := nodesync.StartReplica(ctx, cred, us, path, held); err != nil {
		return panelsync.Credential{}, err
	}
	slog.Info("joined the panel in this process", "url", cred.URL, "node_id", cred.NodeID, "name", name)
	return cred, nil
}

// importOwnUsers hands the users a server managed on its own (`veil user`)
// to the panel it now runs, before the node becomes the panel's replica: the
// first sync would otherwise replace them with the panel's, none on a fresh
// panel. A panel that already has users keeps only its own. The import
// carries each user's usage this month, so the node settles what it counted
// first and does not report it a second time; settling first also lets a
// start that stopped half way import again.
func importOwnUsers(ctx context.Context, ps *store.Store, us *users.Store, group string) error {
	own, err := us.ListUsers(ctx)
	if err != nil || len(own) == 0 {
		return err
	}
	if err := settleUsage(ctx, us); err != nil {
		return err
	}
	err = ps.ImportLocalUsers(ctx, own, group, time.Now())
	if errors.Is(err, store.ErrPanelHasUsers) {
		slog.Warn("the panel already has users, so this server's own users are not added to it; the panel's users replace them",
			"server_users", len(own))
		return nil
	}
	if err != nil {
		return fmt.Errorf("add this server's users to the panel: %w", err)
	}
	slog.Info("added this server's users to the panel; reset a user's key there to get them a link",
		"users", len(own))
	return nil
}

// settleUsage drops the usage us holds for a panel, a standalone store
// counting all it ever served there, once the users' totals have been
// carried over otherwise.
func settleUsage(ctx context.Context, us *users.Store) error {
	for {
		batch, err := us.TakeUsageBatch(ctx)
		if err != nil || len(batch.Bytes) == 0 {
			return err
		}
		if err := us.AckUsageBatch(ctx, batch.Seq); err != nil {
			return err
		}
	}
}

// keepLocal saves cred again when the panel's URL or pin changed since it was
// issued, so the credential keeps naming the panel it belongs to.
func keepLocal(cred panelsync.Credential, p *panel.Panel, path string) (panelsync.Credential, error) {
	if cred.URL != p.PublicURL || cred.PinSHA256 != p.PinSHA256 {
		cred.URL, cred.PinSHA256 = p.PublicURL, p.PinSHA256
		if err := cred.Save(path); err != nil {
			return panelsync.Credential{}, fmt.Errorf("save panel credential: %w", err)
		}
	}
	slog.Info("node is joined to the panel in this process", "node_id", cred.NodeID)
	return cred, nil
}
