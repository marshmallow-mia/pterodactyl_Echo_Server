package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/core"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/panel"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

func TestAccountScreen(t *testing.T) {
	m := New(context.Background(), t.TempDir())
	m.account = &accountInfo{discordID: "100000000000000001", username: "host"}
	if v := ansi.Strip(m.renderAccount()); !strings.Contains(v, "signed in as host") || !strings.Contains(v, "100000000000000001") {
		t.Errorf("screen:\n%s", v)
	}
	m.account = &accountInfo{err: auth.ErrBadCredentials}
	if v := ansi.Strip(m.renderAccount()); !strings.Contains(v, "did not accept") {
		t.Errorf("screen:\n%s", v)
	}
}

// Servers without an account: the dashboard says what to press.
func TestDashboardAsksForTheAccount(t *testing.T) {
	m := New(context.Background(), t.TempDir())
	m.servers = []core.Server{{Panel: panel.Server{Name: "Echo VR 1", Identifier: "abc"}, Port: 6792, Power: "running"}}
	m.App = &core.App{Cfg: pcfg.New(), Secrets: pcfg.Secrets{}}
	if v := ansi.Strip(m.render()); !strings.Contains(v, "press c") {
		t.Errorf("dashboard:\n%s", v)
	}
	m.App.Secrets.SetAccount(auth.Account{DiscordID: "100000000000000001", Password: "x"})
	if d := m.accountDetail(); d != "" {
		t.Errorf("detail %q", d)
	}
}
