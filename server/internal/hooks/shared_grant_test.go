package hooks_test

import (
	"context"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/workflows"
)

func TestPollSharedGrant(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	s := service(t, e.app)
	id := enabledWorkflow(t, e.app)
	source := hooks.Source{Service: "slack", Capability: "message.posted"}
	mustExec(t, e.app, `UPDATE nodes SET service='slack', type='message.posted',
		params='{"channel":"C1"}' WHERE workflow_id=$1`, id)
	mustExec(t, e.app, `INSERT INTO connections(user_id,service)
		SELECT user_id,'slack' FROM workflows WHERE id=$1`, id)

	checkTargets := func(want int) {
		t.Helper()
		targets, err := s.PollTargets(ctx)
		if err != nil || len(targets) != want || (want == 1 && targets[0] != (hooks.PollTarget{WorkflowID: id, Source: source})) {
			t.Fatalf("targets = %v, want %d: %v", targets, want, err)
		}
	}
	checkTargets(0)
	mustExec(t, e.app, `WITH grant_row AS (
		INSERT INTO shared_oauth_grants(service,tenant_id,subject_id,token_ciphertext)
		VALUES ('slack','T1','U1','encrypted') RETURNING id
	) UPDATE connections SET shared_grant_id=grant_row.id FROM grant_row`)
	checkTargets(1)
	calls := 0
	pollers := hooks.Pollers{source: func(_ context.Context, req hooks.PollRequest) (hooks.Page, error) {
		calls++
		if req.Tenant != "T1" || req.Parameters["channel"] != "C1" {
			t.Fatal("wrong workspace or channel")
		}
		if calls == 1 {
			return hooks.Page{Next: "first", Occurrences: []hooks.Occurrence{occurrence("1")}}, nil
		}
		// Revocation after dispatch invalidates the response before commit.
		mustExec(t, e.app, `UPDATE shared_oauth_grants SET reconnect_required=true`)
		return hooks.Page{Next: "stale", Occurrences: []hooks.Occurrence{occurrence("2")}}, nil
	}}
	for range 3 {
		if _, err := s.Poll(ctx, id, pollers); err != nil {
			t.Fatal(err)
		}
	}
	if cursor, err := s.Cursor(ctx, id); err != nil || cursor != "first" || calls != 2 {
		t.Fatalf("cursor=%q, calls=%d, err=%v", cursor, calls, err)
	}
	checkTargets(0)
	wantStored(t, e.app, 1)
}

func TestPollBoundaryFollowsSourceEdits(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	s := service(t, e.app)
	user := scalar[string](t, e.app, `INSERT INTO users(email) VALUES ('owner@example.test') RETURNING id`)
	mustExec(t, e.app, `INSERT INTO connections(user_id,service,token_ciphertext) VALUES ($1,'chat','grant')`, user)
	store := workflows.NewStore(e.app, []catalog.Service{{
		ID: "chat", Actions: []catalog.Capability{
			{ID: "posted", Parameters: []catalog.Parameter{{Name: "channel", Type: catalog.String}}},
			{ID: "unconfigured"},
		},
		Reactions: []catalog.Capability{{ID: "reply"}},
	}})
	def := workflows.Definition{Name: "Test", Trigger: workflows.Node{ID: "start", Service: "chat", Capability: "posted", Parameters: map[string]any{"channel": "C1"}},
		Reactions: []workflows.Node{{ID: "reply", Service: "chat", Capability: "reply"}}}
	w, p, err := store.Create(ctx, user, def)
	if err != nil || len(p) > 0 {
		t.Fatal(p, err)
	}
	if _, p, err := store.SetEnabled(ctx, user, w.ID, true); err != nil || len(p) > 0 {
		t.Fatal(p, err)
	}
	store.WithPollers(map[string]bool{workflows.PollerKey("chat", "posted"): true})
	bad := def
	bad.Trigger = workflows.Node{ID: "start", Service: "chat", Capability: "unconfigured"}
	if _, p, err := store.Replace(ctx, user, w.ID, bad); err != nil || len(p) != 1 || p[0].Code != workflows.CodeTriggerUnavailable {
		t.Fatal("enabled edit bypassed poller availability", p, err)
	}
	replace := func() {
		t.Helper()
		if _, p, err := store.Replace(ctx, user, w.ID, def); err != nil || len(p) > 0 {
			t.Fatal(p, err)
		}
	}
	var since time.Time
	calls := 0
	pollers := hooks.Pollers{{Service: "chat", Capability: "posted"}: func(_ context.Context, req hooks.PollRequest) (hooks.Page, error) {
		calls++
		switch calls {
		case 1:
			since = req.Since
		case 2:
			if req.Cursor != "first" || !req.Since.Equal(since) {
				t.Fatal("reaction edit reset progress")
			}
			def.Trigger.Parameters["channel"] = "C2"
			replace()
			return hooks.Page{Next: "stale", Occurrences: []hooks.Occurrence{occurrence("old-channel")}}, nil
		case 3:
			if req.Cursor != "" || !req.Since.After(since) || req.Parameters["channel"] != "C2" {
				t.Fatal("source edit retained stale progress")
			}
		}
		return hooks.Page{Next: "first"}, nil
	}}
	for range 3 {
		if _, err := s.Poll(ctx, w.ID, pollers); err != nil {
			t.Fatal(err)
		}
		if calls == 1 {
			def.Reactions[0].ID = "other"
			replace()
		}
	}
	if calls != 3 {
		t.Fatal("missing polls")
	}
	wantStored(t, e.app, 0)
}
