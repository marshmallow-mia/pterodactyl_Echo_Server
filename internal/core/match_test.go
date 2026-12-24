package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/instance"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/status"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// fakeFleet serves two running Echo VR servers (abc idle, def in a match) and
// records the power signals sent to them.
func fakeFleet(t *testing.T, wings string) (*App, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var power []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/application/servers", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[
			{"attributes":{"id":1,"uuid":"s-1","identifier":"abc","name":"Echo VR 1","egg":5,"container":{"image":"img","environment":{}}}},
			{"attributes":{"id":2,"uuid":"s-2","identifier":"def","name":"Echo VR 2","egg":5,"container":{"image":"img","environment":{}}}}
		],"meta":{"pagination":{"total_pages":1}}}`))
	})
	mux.HandleFunc("PATCH /api/application/servers/{id}/startup", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("GET /api/client/servers/{id}/resources", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"attributes":{"current_state":"running"}}`))
	})
	mux.HandleFunc("POST /api/client/servers/{id}/power", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		power = append(power, r.PathValue("id"))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg := pcfg.New()
	cfg.Panel.URL, cfg.Panel.Kind, cfg.Panel.EggID, cfg.Panel.WingsData = srv.URL, "pelican", 5, wings
	a := &App{Dir: t.TempDir(), Cfg: cfg, Secrets: pcfg.Secrets{pcfg.SecretAppKey: "app", pcfg.SecretClientKey: "client"}}
	setState(t, wings, "s-1", status.StateRegistered)
	setState(t, wings, "s-2", status.StateInSession)
	return a, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), power...)
	}
}

func setState(t *testing.T, wings, uuid string, st status.State) {
	t.Helper()
	os.MkdirAll(filepath.Join(wings, uuid), 0o755)
	if err := status.Write(filepath.Join(wings, uuid, status.FileName), status.Status{State: st}); err != nil {
		t.Fatal(err)
	}
}

// The account goes to every server: running ones without a match restart.
func TestApplyAccount(t *testing.T) {
	a, power := fakeFleet(t, t.TempDir())
	a.Secrets.SetAccount(auth.Account{DiscordID: "100000000000000001", Password: "pw"})
	var said []string
	if err := a.applyAccount(context.Background(), func(s string) { said = append(said, s) }); err != nil {
		t.Fatal(err)
	}
	if p := power(); len(p) != 1 || p[0] != "abc" {
		t.Errorf("restarted %v, said %v", p, said)
	}
	if strings.Contains(strings.Join(said, " "), "pw") {
		t.Errorf("said %v", said)
	}
}

// A server keeps the account an admin gave it in the panel.
func TestEnvAccount(t *testing.T) {
	a := &App{Cfg: pcfg.New(), Secrets: pcfg.Secrets{"NEVR_DISCORD_ID": "1", "NEVR_PASSWORD": "stored"}}
	if e := a.Env(instance.Settings{}, auth.Account{}); e["EVR_DISCORD_ID"] != "1" || e["EVR_PASSWORD"] != "stored" {
		t.Errorf("env %v", e)
	}
	if e := a.Env(instance.Settings{}, accountFromEnv(map[string]string{"NEVR_DISCORD_ID": "2", "NEVR_PASSWORD": "own"})); e["EVR_DISCORD_ID"] != "2" || e["EVR_PASSWORD"] != "own" {
		t.Errorf("env %v", e)
	}
}
