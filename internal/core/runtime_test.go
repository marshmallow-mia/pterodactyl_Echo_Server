package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/echors"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/status"

	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// installed puts a fake installed version into a's store.
func installed(t *testing.T, a *App, in echors.Installed) {
	t.Helper()
	dir := filepath.Join(a.Cfg.StoreDir(), in.Tag)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(in)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Picking a version keeps the servers on it, as the launcher's picker does:
// it becomes current and the policy is pinned to it, so the next update check
// doesn't move them away.
func TestStayOnPinsWhatItPicks(t *testing.T) {
	cfg := pcfg.New()
	cfg.DataDir = t.TempDir()
	cfg.Runtime.Channel = "beta"
	a := &App{Dir: t.TempDir(), Cfg: cfg, Secrets: pcfg.Secrets{}}
	installed(t, a, echors.Installed{Tag: "v0.8.4"})
	installed(t, a, echors.Installed{Tag: "v0.8.3"})
	installed(t, a, echors.Installed{Tag: "v0.8.2", Bad: "canary failed"})
	if err := a.Store().Use("v0.8.4"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if err := a.StayOn(ctx, "v0.8.3"); err != nil {
		t.Fatal(err)
	}
	r := a.Cfg.Runtime
	if cur := a.Store().Current(); cur != "v0.8.3" || r.Channel != "pinned" || r.Pinned != "v0.8.3" {
		t.Fatalf("after StayOn: current %s, runtime %+v", cur, r)
	}
	saved, err := pcfg.Load(a.Dir)
	if err != nil || saved.Runtime.Channel != "pinned" || saved.Runtime.Pinned != "v0.8.3" {
		t.Fatalf("saved %+v (%v)", saved.Runtime, err)
	}

	// A rollback stays too: back on 0.8.4, pinned to it.
	if tag, err := a.StayOnPrevious(ctx); err != nil || tag != "v0.8.4" {
		t.Fatalf("StayOnPrevious = %s, %v", tag, err)
	}
	if cur := a.Store().Current(); cur != "v0.8.4" || a.Cfg.Runtime.Pinned != "v0.8.4" {
		t.Fatalf("after rollback: current %s, pinned %s", cur, a.Cfg.Runtime.Pinned)
	}

	// A version whose rollout failed is refused, and nothing changes.
	if err := a.StayOn(ctx, "v0.8.2"); err == nil {
		t.Fatal("StayOn took a version marked bad")
	}
	if cur := a.Store().Current(); cur != "v0.8.4" || a.Cfg.Runtime.Pinned != "v0.8.4" {
		t.Fatalf("after a refused pick: current %s, pinned %s", cur, a.Cfg.Runtime.Pinned)
	}
}

// After a version is picked, an idle server still on another version is
// restarted now (it picks up current only when its game starts); one in a
// match, one pinned to its own version and one on another node are left alone.
func TestApplyRuntimeRestartsIdleOnOtherVersion(t *testing.T) {
	var mu sync.Mutex
	var power []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/application/servers", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[
			{"attributes":{"id":1,"uuid":"s-1","identifier":"abc","name":"Echo VR 1","egg":5,"container":{"image":"img","environment":{}}}},
			{"attributes":{"id":2,"uuid":"s-2","identifier":"def","name":"Echo VR 2","egg":5,"container":{"image":"img","environment":{}}}},
			{"attributes":{"id":3,"uuid":"s-3","identifier":"ghi","name":"Echo VR 3","egg":5,"container":{"image":"img","environment":{"EVR_VERSION":"v0.8.4"}}}},
			{"attributes":{"id":4,"uuid":"s-4","identifier":"jkl","name":"Echo VR 4","egg":5,"container":{"image":"img","environment":{}}}},
			{"attributes":{"id":5,"uuid":"s-5","identifier":"mno","name":"Echo VR 5","egg":5,"node":2,"container":{"image":"img","environment":{}}}}
		],"meta":{"pagination":{"total_pages":1}}}`))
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
	wings := t.TempDir()
	cfg.DataDir = t.TempDir()
	cfg.Panel.URL, cfg.Panel.Kind, cfg.Panel.EggID, cfg.Panel.WingsData = srv.URL, "pelican", 5, wings
	cfg.Panel.NodeID = 1
	cfg.Runtime.Channel, cfg.Runtime.Pinned = "pinned", "v0.8.3"
	a := &App{Dir: t.TempDir(), Cfg: cfg, Secrets: pcfg.Secrets{pcfg.SecretAppKey: "app", pcfg.SecretClientKey: "client"}}
	installed(t, a, echors.Installed{Tag: "v0.8.3"})
	if err := a.Store().Use("v0.8.3"); err != nil {
		t.Fatal(err)
	}
	write := func(uuid string, st status.State, v string) {
		os.MkdirAll(filepath.Join(wings, uuid), 0o755)
		if err := status.Write(filepath.Join(wings, uuid, status.FileName), status.Status{State: st, RuntimeVersion: v}); err != nil {
			t.Fatal(err)
		}
	}
	write("s-1", status.StateRegistered, "0.8.4") // idle, other version: restarted
	write("s-2", status.StateInSession, "0.8.4")  // in a match: switches when it ends
	write("s-3", status.StateRegistered, "0.8.4") // pinned to its own version
	write("s-4", status.StateRegistered, "0.8.3") // already on it
	write("s-5", status.StateRegistered, "0.8.4") // on another node

	if err := a.ApplyRuntime(context.Background(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(power, ","); got != "abc" {
		t.Errorf("restarted %q, want only Echo VR 1", got)
	}
}
