package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/echors"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/update"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// Policy is the runtime policy of the config.
func (a *App) Policy() update.Policy {
	return update.Policy{Channel: a.Cfg.Runtime.Channel, Pinned: a.Cfg.Runtime.Pinned}
}

// Channels returns Echo-RS's channels (name → version), stable first in names.
func (a *App) Channels(ctx context.Context) (names []string, versions map[string]string, err error) {
	versions, err = (&echors.Client{}).Channels(ctx)
	return echors.ChannelNames(versions), versions, err
}

// SetRuntimePolicy saves the channel the servers follow, or the version they
// are pinned to (channel "pinned").
func (a *App) SetRuntimePolicy(channel, pinned string) error {
	old := a.Cfg.Runtime
	a.Cfg.Runtime.Channel, a.Cfg.Runtime.Pinned = echors.ChannelName(channel), pinned
	if err := a.Save(); err != nil {
		a.Cfg.Runtime = old
		return err
	}
	return nil
}

// RuntimePolicyText describes which version the servers follow.
func (a *App) RuntimePolicyText(versions map[string]string) string {
	r := a.Cfg.Runtime
	if r.Channel == "pinned" {
		return "pinned to " + r.Pinned
	}
	if v := versions[r.Channel]; v != "" {
		return "channel " + r.Channel + ", now " + v
	}
	return "channel " + r.Channel
}

// otherNode reports whether s runs on another node of the panel than the one
// configured.
func (a *App) otherNode(s Server) bool {
	return a.Cfg.Panel.NodeID != 0 && s.Panel.Node != 0 && s.Panel.Node != a.Cfg.Panel.NodeID
}

// idleOnOtherVersion reports whether s, a running server of this node that
// follows current, is idle on another version than current. Such a server
// switches by itself only after its next match.
func (a *App) idleOnOtherVersion(s Server) bool {
	cur := a.Store().Current()
	if cur == "" || s.Power != "running" || a.Secrets[pcfg.SecretClientKey] == "" || a.otherNode(s) {
		return false
	}
	if rt := SettingsFromEnv(s.Panel.Env()).Runtime; rt != "" && rt != "current" {
		return false // pinned to its own version
	}
	st := s.Status
	if st == nil || st.Stale(time.Now(), 15*time.Second) || !st.State.Idle() || st.RuntimeVersion == "" {
		return false // unknown, or in a match: it switches when the match ends
	}
	return !echors.SameRelease(st.RuntimeVersion, cur)
}

// ApplyRuntime restarts the idle servers that run another version than the
// current one, so a version picked takes effect now.
func (a *App) ApplyRuntime(ctx context.Context, say func(string)) error {
	list, err := a.Servers(ctx)
	if err != nil {
		return err
	}
	for _, s := range list {
		if !a.idleOnOtherVersion(s) {
			continue
		}
		if err := a.Panel().Power(ctx, s.Panel.Identifier, "restart"); err != nil {
			return fmt.Errorf("%s: %w", s.Name(), err)
		}
		say(fmt.Sprintf("%s: idle on %s, restarting on %s", s.Name(), s.Status.RuntimeVersion, a.Store().Current()))
	}
	return nil
}

// StayOn keeps the servers on the version tag: it is installed if it isn't yet
// and made current, and the policy is pinned to it, so the next update check
// doesn't move the servers away again. Picking a channel ends it. ApplyRuntime
// gives idle servers the change.
func (a *App) StayOn(ctx context.Context, tag string) error {
	st := a.Store()
	inst, err := st.Get(tag)
	if err != nil {
		rel, err := (&echors.Client{}).Find(ctx, tag)
		if err != nil {
			return err
		}
		if inst, err = st.Install(ctx, rel); err != nil {
			return err
		}
		if err := chmodShared(st.Dir); err != nil {
			return err
		}
	}
	if inst.Bad != "" {
		return fmt.Errorf("Echo-RS %s is marked bad: %s (`evr-ptero runtime unmark %s` allows it again)", tag, strings.TrimSpace(inst.Bad), tag)
	}
	// The pin first: should the switch fail, the next update check still
	// moves the servers to the version picked, not away from it.
	if err := a.SetRuntimePolicy("pinned", tag); err != nil {
		return err
	}
	return st.Use(tag)
}

// StayOnPrevious is a rollback that stays: StayOn the previous version.
func (a *App) StayOnPrevious(ctx context.Context) (string, error) {
	prev := a.Store().Previous()
	if prev == "" {
		return "", errors.New("no previous version to roll back to")
	}
	return prev, a.StayOn(ctx, prev)
}
