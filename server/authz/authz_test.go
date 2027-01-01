package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	me        = "session-me"
	them      = "session-them"
	myItem    = "item-mine"
	theirItem = "item-theirs"
)

// own and other are resources that satisfy every condition a grant can have (level, dialog,
// publish kind), so a matrix cell shows the grant alone.
var (
	own   = Resource{Session: me, Item: myItem, Level: LevelPrompting, Dialog: DialogNone, Publish: PublishPush}
	other = Resource{Session: them, Item: theirItem, Level: LevelPrompting, Dialog: DialogNone, Publish: PublishPush}
)

// forIntegration names the integration's item and no session.
var forIntegration = Resource{Item: myItem, Level: LevelPrompting, Dialog: DialogNone}

func TestDecide_should_MatchGrantTable_When_EveryCell(t *testing.T) {
	t.Parallel()
	type row struct {
		operator, agentOwn, agentOther, slack, webhook, jules, peer, hook bool
	}
	const y, n = true, false
	table := map[Capability]row{
		//                 operator own other slack hookin jules peer hook
		CapObserve:       {y, y, y, n, n, n, y, n},
		CapRead:          {y, y, y, n, n, n, n, n},
		CapOperate:       {y, y, y, n, n, n, n, n},
		CapSteer:         {y, y, y, n, n, n, n, n},
		CapLaunch:        {y, y, n, n, y, n, y, n},
		CapAutomate:      {y, y, n, n, n, n, n, n},
		CapTrack:         {y, y, n, n, n, y, n, n},
		CapDecideDeny:    {y, y, n, y, n, n, n, n},
		CapDecideAllow:   {y, n, n, y, n, n, n, n},
		CapPolicyTighten: {y, y, y, n, n, n, n, n},
		CapPolicyLoosen:  {y, n, n, n, n, n, n, n},
		CapPublish:       {y, y, n, n, n, n, n, n},
		CapDestroy:       {y, y, n, n, n, n, n, n},
		CapSecure:        {y, n, n, n, n, n, n, n},
		CapAdmin:         {y, n, n, n, n, n, n, n},
		CapHookDeliver:   {n, n, n, n, n, n, n, y},
	}
	require.Len(t, table, len(agentRules), "every capability needs a row")

	agent := Agent(me, myItem, LevelPrompting)
	for c, want := range table {
		cells := []struct {
			name     string
			p        Principal
			resource Resource
			want     bool
		}{
			{"owner", Owner(), other, want.operator},
			{"operator", Operator(), other, want.operator},
			{"agent own", agent, own, want.agentOwn},
			{"agent other", agent, other, want.agentOther},
			{"slack", External(IntegrationSlack, myItem, LevelPrompting), forIntegration, want.slack},
			{"webhook", External(IntegrationWebhook, myItem, LevelPrompting), forIntegration, want.webhook},
			{"jules", External(IntegrationJules, myItem, LevelPrompting), forIntegration, want.jules},
			{"peer", External(IntegrationPeer, myItem, LevelPrompting), forIntegration, want.peer},
			{"unknown integration", External("other", myItem, LevelPrompting), forIntegration, n},
			{"hook own", Hook(me), Resource{Session: me}, want.hook},
			{"hook other", Hook(me), Resource{Session: them}, n},
			{"run without grants", Run("run-1", myItem, LevelUnprompted), own, n},
			{"system without grants", System("cron", "owner", LevelUnprompted), own, n},
			{"anonymous", Anonymous(), own, n},
		}
		for _, cell := range cells {
			got := Decide(cell.p, c, cell.resource)
			assert.Equal(t, cell.want, got.Allowed, "%s / %s: %s", c, cell.name, got.Reason)
			assert.Equal(t, got.Allowed, got.Reason == "", "%s / %s", c, cell.name)
		}
	}
}

func TestDecide_should_Deny_When_CapabilityUnknown(t *testing.T) {
	t.Parallel()
	for _, p := range []Principal{Owner(), Operator(), Agent(me, myItem, LevelUnprompted), System("cron", "owner", LevelUnprompted, "nope")} {
		assert.Equal(t, Decision{Reason: ReasonUnknownCapability}, Decide(p, "nope", own), p.Kind())
	}
}

func TestDecide_should_CompareLevels_When_AgentTargetsLevel(t *testing.T) {
	t.Parallel()
	agent := Agent(me, myItem, LevelPrompting)
	tests := []struct {
		name  string
		p     Principal
		level Level
		want  bool
	}{
		{"lower", agent, LevelReadOnly, true},
		{"equal", agent, LevelPrompting, true},
		{"higher", agent, LevelPreApproved, false},
		{"target unknown", agent, LevelUnknown, false},
		{"caller unknown", Agent(me, myItem, LevelUnknown), LevelReadOnly, false},
	}
	for _, tc := range tests {
		r := Resource{Session: them, Level: tc.level, Dialog: DialogNone}
		assert.Equal(t, tc.want, Decide(tc.p, CapSteer, r).Allowed, "steer %s", tc.name)
		assert.Equal(t, tc.want, Decide(tc.p, CapOperate, r).Allowed, "operate %s", tc.name)
		child := Resource{Level: tc.level}
		assert.Equal(t, tc.want, Decide(tc.p, CapLaunch, child).Allowed, "launch %s", tc.name)
		assert.Equal(t, tc.want, Decide(tc.p, CapAutomate, child).Allowed, "automate %s", tc.name)
	}
	assert.True(t, Decide(agent, CapOperate, Resource{Session: me, Level: LevelUnprompted}).Allowed, "own session")
	assert.Equal(t, ReasonNoTarget, Decide(agent, CapOperate, Resource{Level: LevelReadOnly}).Reason)
}

func TestDecide_should_RequireDecideAllow_When_TypingWithDialog(t *testing.T) {
	t.Parallel()
	system := func(granted ...Capability) Principal {
		return System("driver", "owner", LevelPrompting, granted...)
	}
	for _, dialog := range []DialogState{DialogPending, DialogUnknown} {
		r := Resource{Session: me, Level: LevelPrompting, Dialog: dialog}
		assert.True(t, Decide(Owner(), CapSteer, r).Allowed)
		assert.True(t, Decide(Operator(), CapSteer, r).Allowed)
		assert.False(t, Decide(Agent(me, "", LevelUnprompted), CapSteer, r).Allowed, "own session, dialog %d", dialog)
		assert.False(t, Decide(Run("run-1", "", LevelUnprompted, CapSteer, CapDecideAllow), CapSteer, r).Allowed)
		assert.False(t, Decide(External(IntegrationSlack, "", LevelUnprompted), CapSteer, r).Allowed)
		assert.False(t, Decide(system(CapSteer), CapSteer, r).Allowed)
		assert.True(t, Decide(system(CapSteer, CapDecideAllow), CapSteer, r).Allowed)
	}
}

func TestDecide_should_LimitPublish_When_AgentOwnsItem(t *testing.T) {
	t.Parallel()
	agent := Agent(me, myItem, LevelPrompting)
	want := map[PublishKind]bool{
		PublishUnknown: false, PublishPush: true, PublishMergeGreen: true, PublishMerge: false, PublishPost: false,
	}
	for kind, allowed := range want {
		assert.Equal(t, allowed, Decide(agent, CapPublish, Resource{Item: myItem, Publish: kind}).Allowed, "kind %d", kind)
		assert.True(t, Decide(Owner(), CapPublish, Resource{Item: theirItem, Publish: kind}).Allowed)
	}
}

func TestDecide_should_RequireOwnTarget_When_ResourceNamesOne(t *testing.T) {
	t.Parallel()
	agent := Agent(me, myItem, LevelPrompting)
	for _, c := range []Capability{CapDecideDeny, CapDestroy} {
		assert.True(t, Decide(agent, c, Resource{Session: me}).Allowed, c)
		assert.True(t, Decide(agent, c, Resource{Item: myItem}).Allowed, c)
		assert.False(t, Decide(agent, c, Resource{}).Allowed, c)
		assert.False(t, Decide(agent, c, Resource{Session: me, Item: theirItem}).Allowed, c)
		assert.False(t, Decide(agent, c, Resource{Session: them, Item: myItem}).Allowed, c)
	}
	assert.False(t, Decide(agent, CapTrack, Resource{Session: me}).Allowed, "track needs an item")
	assert.False(t, Decide(Agent(me, "", LevelPrompting), CapTrack, Resource{Item: myItem}).Allowed, "unlinked agent")
}

func TestDecide_should_LimitRun_When_RoleDeclaresCapabilities(t *testing.T) {
	t.Parallel()
	declared := []Capability{CapRead, CapTrack, CapDecideAllow, CapPolicyLoosen, CapSecure, CapAdmin}
	run := Run("run-1", myItem, LevelPrompting, declared...)
	assert.True(t, Decide(run, CapRead, other).Allowed)
	assert.True(t, Decide(run, CapTrack, Resource{Item: myItem}).Allowed)
	assert.False(t, Decide(run, CapTrack, Resource{Item: theirItem}).Allowed)
	assert.False(t, Decide(run, CapObserve, own).Allowed, "undeclared")
	for _, c := range []Capability{CapDecideAllow, CapPolicyLoosen, CapSecure, CapAdmin} {
		assert.False(t, Decide(run, c, own).Allowed, c)
	}
	// A run's id is not a session id.
	assert.False(t, Decide(Run(me, "", LevelReadOnly, CapOperate), CapOperate, own).Allowed)
}

func TestDecide_should_LimitSystem_When_ComponentDeclaresCapabilities(t *testing.T) {
	t.Parallel()
	all := make([]Capability, 0, len(agentRules))
	for c := range agentRules {
		all = append(all, c)
	}
	system := System("cron", "owner", LevelPrompting, all...)
	for _, c := range all {
		want := c != CapPolicyLoosen && c != CapSecure && c != CapHookDeliver
		assert.Equal(t, want, Decide(system, c, other).Allowed, c)
	}
	higher := Resource{Session: them, Level: LevelUnprompted, Dialog: DialogNone}
	for _, c := range []Capability{CapOperate, CapSteer, CapLaunch, CapAutomate} {
		assert.Equal(t, ReasonLevel, Decide(system, c, higher).Reason, c)
	}
	assert.Equal(t, "owner", system.OnBehalfOf())
}

func TestPrincipal_should_BeAnonymous_When_IdentifierMissing(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]Principal{
		"zero":        {},
		"agent":       Agent("", myItem, LevelPrompting),
		"run":         Run("", myItem, LevelPrompting, CapRead),
		"hook":        Hook(""),
		"system":      System("", "owner", LevelPrompting, CapRead),
		"integration": External("", myItem, LevelPrompting),
	} {
		assert.Equal(t, Anonymous(), p, name)
		assert.Equal(t, ReasonAnonymous, Decide(p, CapObserve, Resource{}).Reason, name)
	}
}

func TestPrincipal_should_KeepGrants_When_CallerMutatesSlice(t *testing.T) {
	t.Parallel()
	granted := []Capability{CapRead}
	run := Run("run-1", "", LevelPrompting, granted...)
	granted[0] = CapObserve
	assert.True(t, Decide(run, CapRead, Resource{}).Allowed)
	assert.False(t, Decide(run, CapObserve, Resource{}).Allowed)
}

func TestRequire_should_RefuseWithReason_When_NotAllowed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	err := Require(ctx, CapObserve, Resource{})
	require.ErrorIs(t, err, ErrDenied)
	var denied *DeniedError
	require.True(t, errors.As(err, &denied))
	assert.Equal(t, ReasonNoPrincipal, denied.Reason)

	agentCtx := WithPrincipal(ctx, Agent(me, "", LevelPrompting))
	require.NoError(t, Require(agentCtx, CapObserve, Resource{}))
	err = Require(agentCtx, CapSecure, Resource{})
	require.ErrorIs(t, err, ErrDenied)
	assert.EqualError(t, err, "authz: agent denied secure: capability is not granted to this caller")

	p, ok := FromContext(agentCtx)
	require.True(t, ok)
	assert.Equal(t, KindAgent, p.Kind())
	assert.Equal(t, me, p.ID())
}
