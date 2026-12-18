package nodesync

import (
	"context"
	"testing"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// recordingControl is a Control that remembers what the agent handed it.
type recordingControl struct {
	setCalls  int
	profile   *panelsync.Profile
	ran       []panelsync.Command
	pending   []panelsync.CommandResult
	delivered []panelsync.CommandResult
}

func (c *recordingControl) Status() *panelsync.ProfileStatus { return &panelsync.ProfileStatus{} }
func (c *recordingControl) SetProfile(p *panelsync.Profile)  { c.setCalls, c.profile = c.setCalls+1, p }
func (c *recordingControl) Run(cmd panelsync.Command)        { c.ran = append(c.ran, cmd) }
func (c *recordingControl) Results() []panelsync.CommandResult {
	return c.pending
}
func (c *recordingControl) Delivered(sent []panelsync.CommandResult) {
	c.delivered = append(c.delivered, sent...)
}

// A panel older than protocol 2 answers without a version: the node keeps
// whatever profile it runs and its results wait for a panel that reads them.
func TestOldPanelLeavesNodeControlAlone(t *testing.T) {
	p := newFakePanel(t)
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse { return panelsync.PollResponse{Full: true} }
	a := newAgent(t, p)
	ctl := &recordingControl{pending: []panelsync.CommandResult{{ID: "c0", Status: panelsync.ResultOK}}}
	a.Control = ctl
	if _, err := a.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if req := p.poll(0); req.Protocol != panelsync.Protocol || req.Profile == nil || len(req.Results) != 1 {
		t.Fatalf("request = %+v, want protocol 2 with the profile status and the result", req)
	}
	if ctl.setCalls != 0 || len(ctl.delivered) != 0 {
		t.Fatal("an old panel's answer changed the profile or dropped results")
	}
}

func TestProtocol2AnswerReachesControl(t *testing.T) {
	p := newFakePanel(t)
	prof := &panelsync.Profile{ID: "prof-1", Revision: 2}
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Full: true, Protocol: 2, Profile: prof,
			Commands: []panelsync.Command{{ID: "c1", Kind: panelsync.CommandLogs, Lines: 10}}}
	}
	a := newAgent(t, p)
	ctl := &recordingControl{pending: []panelsync.CommandResult{{ID: "c0", Status: panelsync.ResultOK}}}
	a.Control = ctl
	if _, err := a.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ctl.profile == nil || ctl.profile.Revision != 2 || len(ctl.ran) != 1 || ctl.ran[0].Lines != 10 {
		t.Fatalf("control got profile %+v and commands %+v", ctl.profile, ctl.ran)
	}
	if len(ctl.delivered) != 1 || ctl.delivered[0].ID != "c0" {
		t.Fatalf("delivered = %+v, want the result the poll carried", ctl.delivered)
	}
}

// The panel marks commands delivered once its answer leaves, so a node that
// fails to store the answer's users still runs them and drops the results
// the panel already has.
func TestCommandsRunWhenTheUsersFailToApply(t *testing.T) {
	p := newFakePanel(t)
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Full: true, Protocol: 2,
			Users:    []panelsync.UserRecord{rec("u1", "suspended")},
			Commands: []panelsync.Command{{ID: "c1", Kind: panelsync.CommandDrain}}}
	}
	a := newAgent(t, p)
	ctl := &recordingControl{pending: []panelsync.CommandResult{{ID: "c0", Status: panelsync.ResultOK}}}
	a.Control = ctl
	if _, err := a.PollOnce(context.Background()); err == nil {
		t.Fatal("a user with an unknown status was applied")
	}
	if len(ctl.ran) != 1 || ctl.ran[0].ID != "c1" {
		t.Fatalf("ran %+v, want the delivered command c1", ctl.ran)
	}
	if len(ctl.delivered) != 1 || ctl.delivered[0].ID != "c0" {
		t.Fatalf("delivered = %+v, want the result the poll carried", ctl.delivered)
	}
}
