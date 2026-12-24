package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/status"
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

// The dashboard and the account screen show each waiting server's link.
func TestLinksAreShown(t *testing.T) {
	const url = "https://echovrce.com/login/device?code=TEST"
	m := New(context.Background(), t.TempDir())
	st := &status.Status{State: status.StateAwaitingApproval, UpdatedAt: time.Now(), SignInURL: url, SignInExpires: time.Now().Add(5 * time.Minute)}
	m.servers = []core.Server{{Panel: panel.Server{Name: "Echo VR 1", Identifier: "abc"}, Port: 6792, Power: "starting", Status: st}}
	m.App = &core.App{Cfg: pcfg.New(), Secrets: pcfg.Secrets{}}
	if v := ansi.Strip(m.render()); !strings.Contains(v, "Echo VR 1 waits for its sign-in") || !strings.Contains(v, url) {
		t.Errorf("dashboard:\n%s", v)
	}
	m.account = &accountInfo{servers: []core.SignIn{{Server: "Echo VR 1", URL: url}, {Server: "Echo VR 2", SignedIn: true, Username: "host"}}}
	if v := ansi.Strip(m.renderAccount()); !strings.Contains(v, url) || !strings.Contains(v, "Echo VR 2  signed in as host") {
		t.Errorf("screen:\n%s", v)
	}
	st.State = status.StateRegistered
	if d := m.accountDetail(); d != "" {
		t.Errorf("detail %q", d)
	}
}
