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
// publish target), so a matrix cell shows the grant alone.
var (
	own   = Resource{Session: me, Item: myItem, Level: LevelPrompting, Dialog: DialogNone, Publish: PublishPush, Target: TargetItemBranch}
	other = Resource{Session: them, Item: theirItem, Level: LevelPrompting, Dialog: DialogNone, Publish: PublishPush, Target: TargetItemBranch}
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
			{"system without grants", System("cron", Owner(), LevelUnprompted), own, n},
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
	for _, p := range []Principal{Owner(), Operator(), Agent(me, myItem, LevelUnprompted), System("cron", Owner(), LevelUnprompted, "nope")} {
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
		return System("driver", Owner(), LevelPrompting, granted...)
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
	push := Resource{Item: myItem, Publish: PublishPush, Target: TargetItemBranch}
	merge := Resource{Item: myItem, Publish: PublishMergeGreen, Target: TargetItemPR, PR: 7}
	with := func(r Resource, change func(*Resource)) Resource {
		change(&r)
		return r
	}
	tests := []struct {
		name string
		r    Resource
		want bool
	}{
		{"push to item branch", push, true},
		{"green merge of item pr", merge, true},
		{"push to default branch", with(push, func(r *Resource) { r.Target = TargetDefaultBranch }), false},
		{"push elsewhere", with(push, func(r *Resource) { r.Target = TargetOther }), false},
		{"push unspecified target", with(push, func(r *Resource) { r.Target = TargetUnknown }), false},
		{"push to a pr target", with(push, func(r *Resource) { r.Target = TargetItemPR }), false},
		{"force push", with(push, func(r *Resource) { r.Publish = PublishForcePush }), false},
		{"merge unspecified target", with(merge, func(r *Resource) { r.Target = TargetUnknown }), false},
		{"merge to a branch target", with(merge, func(r *Resource) { r.Target = TargetItemBranch }), false},
		{"merge without pr number", with(merge, func(r *Resource) { r.PR = 0 }), false},
		{"merge without green checks", with(merge, func(r *Resource) { r.Publish = PublishMerge }), false},
		{"post", with(push, func(r *Resource) { r.Publish = PublishPost }), false},
		{"unspecified kind", with(push, func(r *Resource) { r.Publish = PublishUnknown }), false},
		{"another item", with(push, func(r *Resource) { r.Item = theirItem }), false},
		{"no item", with(push, func(r *Resource) { r.Item = "" }), false},
		{"own session, no item", with(push, func(r *Resource) { r.Item, r.Session = "", me }), false},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, Decide(agent, CapPublish, tc.r).Allowed, tc.name)
		assert.True(t, Decide(Owner(), CapPublish, tc.r).Allowed, "owner %s", tc.name)
	}
}

func TestDecide_should_RequireOwnTarget_When_ResourceNamesOne(t *testing.T) {
	t.Parallel()
	agent := Agent(me, myItem, LevelPrompting)
	for _, c := range []Capability{CapDecideDeny, CapDestroy} {
		assert.True(t, Decide(agent, c, Resource{Session: me}).Allowed, c)
		assert.True(t, Decide(agent, c, Resource{Session: me, Item: myItem}).Allowed, c)
		assert.False(t, Decide(agent, c, Resource{Item: myItem}).Allowed, "%s: whole item", c)
		assert.False(t, Decide(agent, c, Resource{}).Allowed, c)
		assert.False(t, Decide(agent, c, Resource{Session: me, Item: theirItem}).Allowed, c)
		assert.False(t, Decide(agent, c, Resource{Session: them, Item: myItem}).Allowed, c)
	}
	assert.False(t, Decide(agent, CapTrack, Resource{Session: me}).Allowed, "track needs an item")
	assert.False(t, Decide(agent, CapTrack, Resource{Session: them, Item: myItem}).Allowed, "another session")
	assert.False(t, Decide(Agent(me, "", LevelPrompting), CapTrack, Resource{Item: myItem}).Allowed, "unlinked agent")
}

func TestDecide_should_Deny_When_LevelOutOfRange(t *testing.T) {
	t.Parallel()
	for _, bad := range []Level{-1, LevelUnknown, LevelUnprompted + 1, 99} {
		callers := map[string]Principal{
			"agent":   Agent(me, myItem, bad),
			"system":  System("cron", Owner(), bad, CapLaunch),
			"webhook": External(IntegrationWebhook, "", bad),
			"peer":    External(IntegrationPeer, "", bad),
		}
		for name, p := range callers {
			assert.Equal(t, ReasonLevel, Decide(p, CapLaunch, Resource{Level: LevelReadOnly}).Reason, "caller %s level %d", name, bad)
		}
		targets := map[string]Principal{
			"agent":   Agent(me, myItem, LevelUnprompted),
			"system":  System("cron", Owner(), LevelUnprompted, CapLaunch),
			"webhook": External(IntegrationWebhook, "", LevelUnprompted),
			"peer":    External(IntegrationPeer, "", LevelUnprompted),
		}
		for name, p := range targets {
			assert.Equal(t, ReasonLevel, Decide(p, CapLaunch, Resource{Level: bad}).Reason, "%s target level %d", name, bad)
		}
	}
}

func TestDecide_should_LimitIntegration_When_LevelOrTargetDiffers(t *testing.T) {
	t.Parallel()
	for _, name := range []Integration{IntegrationWebhook, IntegrationPeer} {
		p := External(name, "", LevelPrompting)
		assert.True(t, Decide(p, CapLaunch, Resource{Level: LevelReadOnly}).Allowed, "%s lower", name)
		assert.False(t, Decide(p, CapLaunch, Resource{Level: LevelPreApproved}).Allowed, "%s higher", name)
	}
	named := Resource{Session: them, Level: LevelPrompting}
	assert.False(t, Decide(External(IntegrationWebhook, "", LevelPrompting), CapLaunch, named).Allowed)
	assert.True(t, Decide(External(IntegrationPeer, "", LevelPrompting), CapLaunch, named).Allowed)

	jules := External(IntegrationJules, myItem, LevelPrompting)
	assert.True(t, Decide(jules, CapTrack, Resource{Item: myItem}).Allowed)
	assert.False(t, Decide(jules, CapTrack, Resource{Item: theirItem}).Allowed)
	assert.False(t, Decide(jules, CapTrack, Resource{}).Allowed)
	assert.False(t, Decide(jules, CapTrack, Resource{Session: them, Item: myItem}).Allowed)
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

func allCapabilities() []Capability {
	all := make([]Capability, 0, len(agentRules))
	for c := range agentRules {
		all = append(all, c)
	}
	return all
}

func TestDecide_should_LimitSystem_When_ComponentDeclaresCapabilities(t *testing.T) {
	t.Parallel()
	for _, origin := range []Principal{Owner(), Operator()} {
		system := System("cron", origin, LevelPrompting, allCapabilities()...)
		for _, c := range allCapabilities() {
			want := c != CapPolicyLoosen && c != CapSecure && c != CapHookDeliver
			assert.Equal(t, want, Decide(system, c, other).Allowed, c)
		}
		higher := Resource{Session: them, Level: LevelUnprompted, Dialog: DialogNone}
		for _, c := range []Capability{CapOperate, CapSteer, CapLaunch, CapAutomate} {
			assert.Equal(t, ReasonLevel, Decide(system, c, higher).Reason, c)
		}
		assert.Equal(t, origin, system.OnBehalfOf())
	}
}

func TestDecide_should_LimitSystemPublish_When_KindNeedsChecks(t *testing.T) {
	t.Parallel()
	system := System("merger", Owner(), LevelUnprompted, CapPublish)
	want := map[PublishKind]bool{
		PublishUnknown: false, PublishPush: true, PublishForcePush: true, PublishMergeGreen: true,
		PublishMerge: false, PublishPost: true, PublishPost + 1: false,
	}
	for kind, allowed := range want {
		assert.Equal(t, allowed, Decide(system, CapPublish, Resource{Publish: kind}).Allowed, "kind %d", kind)
	}
}

func TestDecide_should_NotRaiseAuthority_When_SystemActsForAnother(t *testing.T) {
	t.Parallel()
	agent := Agent(me, myItem, LevelPrompting)
	system := System("driver", agent, LevelUnprompted, allCapabilities()...)
	for _, c := range []Capability{CapDecideAllow, CapPolicyLoosen, CapSecure, CapAdmin} {
		assert.False(t, Decide(system, c, own).Allowed, c)
	}
	assert.False(t, Decide(system, CapSteer, Resource{Session: me, Level: LevelPrompting}).Allowed, "dialog")
	assert.True(t, Decide(system, CapSteer, own).Allowed)
	assert.False(t, Decide(system, CapDestroy, other).Allowed, "another session")
	assert.False(t, Decide(system, CapLaunch, Resource{Level: LevelUnprompted}).Allowed, "above the agent")
	assert.True(t, Decide(system, CapPublish, own).Allowed, "push to own item branch")
	merge := Resource{Item: myItem, Publish: PublishMergeGreen, Target: TargetItemPR, PR: 7}
	assert.True(t, Decide(agent, CapPublish, merge).Allowed)
	assert.False(t, Decide(system, CapPublish, merge).Allowed, "merge for an agent")

	webhook := System("cron", External(IntegrationWebhook, "", LevelReadOnly), LevelUnprompted, CapLaunch, CapDestroy)
	assert.True(t, Decide(webhook, CapLaunch, Resource{Level: LevelReadOnly}).Allowed)
	assert.False(t, Decide(webhook, CapLaunch, Resource{Level: LevelPrompting}).Allowed)
	assert.False(t, Decide(webhook, CapDestroy, own).Allowed)
}

func TestPrincipal_should_BeAnonymous_When_IdentifierMissing(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]Principal{
		"zero":         {},
		"agent":        Agent("", myItem, LevelPrompting),
		"run":          Run("", myItem, LevelPrompting, CapRead),
		"hook":         Hook(""),
		"system":       System("", Owner(), LevelPrompting, CapRead),
		"unattributed": System("cron", Anonymous(), LevelPrompting, CapRead),
		"integration":  External("", myItem, LevelPrompting),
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
