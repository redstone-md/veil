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
func enrollLocal(ctx context.Context, p *panel.Panel, us *users.Store, path, name string) (panelsync.Credential, error) {
	// A replica's users may be another panel's.
	held := nodesync.KeepHeldUsers
	if us.Replica() {
		held = nodesync.DropHeldUsers
	}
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
		// the node: the users held now may not be this panel's.
		held = nodesync.DropHeldUsers
	}

	now := time.Now()
	defaults, err := p.Store.GetDefaults(ctx)
	if err != nil {
		return panelsync.Credential{}, err
	}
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
