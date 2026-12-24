package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// ErrNotSetUp means the panel was not prepared for Echo VR servers.
var ErrNotSetUp = errors.New("the panel is not set up for Echo VR servers yet")

// SignInNote explains how servers sign in.
const SignInNote = "the servers register with your EchoVRCE host account: its Discord ID and its EchoVRCE password (not Discord's)"

// CheckAccount asks EchoVRCE whether it takes acc and returns its name.
func CheckAccount(ctx context.Context, acc auth.Account) (string, error) {
	if err := acc.Validate(); err != nil {
		return "", err
	}
	s, err := (&auth.Client{}).Login(ctx, acc)
	return s.Username, err
}

// SetAccount checks a Discord ID and password with EchoVRCE, stores them only
// when it takes them, and gives them to every Echo VR server.
func (a *App) SetAccount(ctx context.Context, acc auth.Account, say func(string)) (string, error) {
	name, err := CheckAccount(ctx, acc)
	if err != nil {
		return "", err
	}
	a.Secrets.SetAccount(acc)
	if err := a.Secrets.Save(a.Dir); err != nil {
		return name, err
	}
	say("signed in as " + name)
	return name, a.applyAccount(ctx, say)
}

// applyAccount puts the stored account into every server's egg variables and
// restarts the running ones that host no match.
func (a *App) applyAccount(ctx context.Context, say func(string)) error {
	list, err := a.Servers(ctx)
	if err != nil {
		return err
	}
	for _, s := range list {
		set := SettingsFromEnv(s.Panel.Env())
		if err := a.Panel().UpdateStartup(ctx, s.Panel, a.Cfg.Panel.EggID, orStr(s.Panel.Container.Image, a.Cfg.Image), Startup(s.Panel), a.Env(set, auth.Account{}), true); err != nil {
			return fmt.Errorf("%s: %w", s.Name(), err)
		}
		switch {
		case !s.Up():
			say(s.Name() + ": updated")
		case a.Secrets[pcfg.SecretClientKey] == "":
			say(s.Name() + ": updated; restart it in the panel")
		case s.Busy():
			say(s.Name() + ": updated; in a match, restart it afterwards")
		default:
			if err := a.Panel().Power(ctx, s.Panel.Identifier, "restart"); err != nil {
				return fmt.Errorf("%s: %w", s.Name(), err)
			}
			say(s.Name() + ": updated, restarting")
		}
	}
	return nil
}

// accountFromEnv reads the account in a server's egg variables, 2.x's too.
func accountFromEnv(env map[string]string) auth.Account {
	return auth.Account{DiscordID: orStr(env["EVR_DISCORD_ID"], env["NEVR_DISCORD_ID"]), Password: orStr(env["EVR_PASSWORD"], env["NEVR_PASSWORD"])}
}

// WithoutAccount counts the servers that have no EchoVRCE account to register
// with, such as 2.x's that signed in by a link.
func (a *App) WithoutAccount(ctx context.Context) (int, error) {
	list, err := a.Servers(ctx)
	n := 0
	for _, s := range list {
		if !accountFromEnv(s.Panel.Env()).Complete() {
			n++
		}
	}
	return n, err
}
