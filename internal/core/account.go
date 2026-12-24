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
const SignInNote = "each server shows a link the first time it starts; open it, sign in with your EchoVRCE host account and approve the server. It stays signed in. With the account's Discord ID and EchoVRCE password instead, all servers register without a link"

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

// ForgetAccount removes the stored account, so that each server signs in with a
// link of its own.
func (a *App) ForgetAccount(ctx context.Context, say func(string)) error {
	a.Secrets.SetAccount(auth.Account{})
	if err := a.Secrets.Save(a.Dir); err != nil {
		return err
	}
	return a.applyAccount(ctx, say)
}

// SignIn is a server's sign-in as the host sees it.
type SignIn struct {
	Server   string `json:"server"`
	SignedIn bool   `json:"signed_in"`
	Password bool   `json:"password,omitempty"` // with a Discord ID and password in its variables
	Username string `json:"username,omitempty"`
	URL      string `json:"approve_url,omitempty"` // while it waits for its approval
}

// Text says how the sign-in stands.
func (s SignIn) Text() string {
	switch {
	case s.URL != "":
		return "approve at " + s.URL
	case s.SignedIn && s.Username != "":
		return "signed in as " + s.Username
	case s.SignedIn:
		return "signed in"
	case s.Password:
		return "signs in with a password"
	}
	return "not signed in; start it to get its link"
}

// signIn reads a server's sign-in from its variables, status and volume.
func (a *App) signIn(s Server) SignIn {
	in := SignIn{Server: s.Name(), Password: accountFromEnv(s.Panel.Env()).Password != ""}
	if s.Status != nil {
		in.Username = s.Status.Account
		if s.Up() {
			in.URL = s.Status.SignInURL
		}
	}
	if in.Password {
		in.SignedIn = in.Username != ""
	} else if l, err := auth.ReadLinked(a.volume(s)); err == nil && l.RefreshToken != "" {
		in.SignedIn = true
	}
	return in
}

// SignIns lists the servers' sign-ins.
func (a *App) SignIns(ctx context.Context) ([]SignIn, error) {
	list, err := a.Servers(ctx)
	var out []SignIn
	for _, s := range list {
		out = append(out, a.signIn(s))
	}
	return out, err
}
