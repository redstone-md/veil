package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/nodeprofile"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

func TestCommandLifecycle(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	n := mustJoin(t, s)
	now := time.Unix(1_800_000_000, 0)

	c, err := s.QueueCommand(ctx, n.ID, panelsync.CommandLogs, 50, "alice", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.QueueCommand(ctx, n.ID, panelsync.CommandLogs, 0, "alice", now); !errors.Is(err, ErrCommandInFlight) {
		t.Fatalf("second logs command: err = %v, want ErrCommandInFlight", err)
	}
	if _, err := s.QueueCommand(ctx, "nope", panelsync.CommandLogs, 0, "alice", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown node: err = %v", err)
	}

	cmds, err := s.TakeCommands(ctx, n.ID, now.Add(time.Second))
	if err != nil || len(cmds) != 1 || cmds[0].ID != c.ID || cmds[0].Lines != 50 {
		t.Fatalf("take = %+v, %v", cmds, err)
	}
	if again, _ := s.TakeCommands(ctx, n.ID, now.Add(2*time.Second)); len(again) != 0 {
		t.Fatal("a delivered command was sent again")
	}

	status := &panelsync.ProfileStatus{ID: "prof-x", Revision: 3}
	done, err := s.RecordNodeControl(ctx, n.ID, status, []panelsync.CommandResult{
		{ID: c.ID, Status: panelsync.ResultOK, Output: "line\n"},
		{ID: "cmd-someone-elses", Status: panelsync.ResultOK},
	}, now.Add(5*time.Second))
	if err != nil || len(done) != 1 || done[0].Status != panelsync.ResultOK || done[0].Output != "line\n" {
		t.Fatalf("record = %+v, %v", done, err)
	}
	got, _ := s.GetNode(ctx, n.ID)
	if got.ProfileStatus == nil || *got.ProfileStatus != *status {
		t.Fatalf("profile status = %+v", got.ProfileStatus)
	}
	if _, err := s.QueueCommand(ctx, n.ID, panelsync.CommandLogs, 0, "alice", now); err != nil {
		t.Fatalf("a finished command still blocks its kind: %v", err)
	}
}

func TestCommandsExpire(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	n := mustJoin(t, s)
	now := time.Unix(1_800_000_000, 0)
	queued, _ := s.QueueCommand(ctx, n.ID, panelsync.CommandRestart, 0, "", now)
	delivered, _ := s.QueueCommand(ctx, n.ID, panelsync.CommandUpdate, 0, "", now)
	if _, err := s.TakeCommands(ctx, n.ID, now); err != nil {
		t.Fatal(err)
	}
	// The restart is delivered too; queue another kind that nobody picks up.
	late, _ := s.QueueCommand(ctx, n.ID, panelsync.CommandDrain, 0, "", now)

	list, err := s.ListCommands(ctx, n.ID, 10, now.Add(CommandQueuedTTL+time.Second))
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, c := range list {
		status[c.ID] = c.Status
	}
	if status[late.ID] != CommandExpired || status[delivered.ID] != CommandDelivered || status[queued.ID] != CommandDelivered {
		t.Fatalf("after 10 minutes: %v", status)
	}
	list, _ = s.ListCommands(ctx, n.ID, 10, now.Add(CommandDeliveredTTL+time.Second))
	for _, c := range list {
		if c.Status != CommandExpired {
			t.Fatalf("after 15 minutes %s is %s", c.Kind, c.Status)
		}
	}
	// A result arriving after expiry still counts.
	done, _ := s.RecordNodeControl(ctx, n.ID, nil, []panelsync.CommandResult{{ID: delivered.ID, Status: "failed", Error: "no network"}}, now.Add(time.Hour))
	if len(done) != 1 || done[0].Status != panelsync.ResultFailed {
		t.Fatalf("late result = %+v", done)
	}
}

func TestProfileRevisionAndAssignment(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	n := mustJoin(t, s)
	now := time.Unix(1_800_000_000, 0)
	settings := nodeprofile.Settings{Transports: []nodeprofile.Transport{{Type: "quic", Listen: ":443"}}}
	p, err := s.CreateNodeProfile(ctx, "EU", settings, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateNodeProfile(ctx, "EU", settings, now); !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("duplicate name: %v", err)
	}
	rename := "Europe"
	if p, _ = s.UpdateNodeProfile(ctx, p.ID, &rename, &settings, now); p.Revision != 1 {
		t.Fatalf("same settings moved the revision to %d", p.Revision)
	}
	settings.Transports[0].Listen = ":8443"
	if p, _ = s.UpdateNodeProfile(ctx, p.ID, nil, &settings, now); p.Revision != 2 || p.Name != "Europe" {
		t.Fatalf("profile = %+v, want revision 2", p)
	}

	if err := s.SetNodeProfile(ctx, n.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	wire, err := s.NodeProfileFor(ctx, n.ID)
	if err != nil || wire == nil || wire.Revision != 2 || wire.Settings.Transports[0].Listen != ":8443" {
		t.Fatalf("poll profile = %+v, %v", wire, err)
	}
	if err := s.DeleteNodeProfile(ctx, p.ID); !errors.Is(err, ErrProfileInUse) {
		t.Fatalf("delete in use: %v", err)
	}
	if err := s.SetNodeProfile(ctx, n.ID, ""); err != nil {
		t.Fatal(err)
	}
	if wire, _ = s.NodeProfileFor(ctx, n.ID); wire != nil {
		t.Fatal("an unassigned node still gets a profile")
	}
	if err := s.DeleteNodeProfile(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
}

// A long result is cut on a character boundary, so PostgreSQL takes it.
func TestCommandResultCutKeepsUTF8(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	n := mustJoin(t, s)
	now := time.Unix(1_800_000_000, 0)
	c, _ := s.QueueCommand(ctx, n.ID, panelsync.CommandUpdate, 0, "", now)
	if _, err := s.TakeCommands(ctx, n.ID, now); err != nil {
		t.Fatal(err)
	}
	long := "x" + strings.Repeat("ошибка ", maxCommandError) // odd length: a byte cut splits a letter
	done, err := s.RecordNodeControl(ctx, n.ID, nil, []panelsync.CommandResult{
		{ID: c.ID, Status: panelsync.ResultFailed, Error: long},
	}, now.Add(time.Second))
	if err != nil || len(done) != 1 {
		t.Fatalf("record = %+v, %v", done, err)
	}
	if e := done[0].Error; !utf8.ValidString(e) || len(e) > maxCommandError || e == "" {
		t.Fatalf("stored error: %d bytes, valid %v", len(e), utf8.ValidString(e))
	}
}
