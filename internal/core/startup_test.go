package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/instance"

	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// A server's own startup command (e.g. with EVR_LOG=all) survives a
// change of its settings; it used to be reset to the egg's.
func TestUpdateServerKeepsStartup(t *testing.T) {
	var got string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/application/servers", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"attributes":{"id":1,"uuid":"s-1","identifier":"abc","name":"Echo VR 1","egg":5,
			"container":{"image":"img","startup_command":"env EVR_LOG=all evr-supervisor","environment":{"NEVR_REGIONS":"euw"}}}}],"meta":{"pagination":{"total_pages":1}}}`))
	})
	mux.HandleFunc("PATCH /api/application/servers/1/startup", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		got, _ = body["startup"].(string)
		w.Write([]byte(`{}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg := pcfg.New()
	cfg.Panel.URL, cfg.Panel.Kind, cfg.Panel.EggID, cfg.Panel.WingsData = srv.URL, "pelican", 5, t.TempDir()
	a := &App{Dir: t.TempDir(), Cfg: cfg, Secrets: pcfg.Secrets{}}
	ctx := context.Background()
	s, err := a.Find(ctx, "Echo VR 1")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.UpdateServer(ctx, s, func(set *instance.Settings) { set.TickRate = 60 }, false); err != nil {
		t.Fatal(err)
	}
	if got != "env EVR_LOG=all evr-supervisor" {
		t.Errorf("startup %q", got)
	}
}

// Setup gives a 2.x server's settings back after its egg changed: a panel drops
// the values of variables the new egg doesn't have.
func TestOldSettingsSurviveTheNewEgg(t *testing.T) {
	env := `{"NEVR_REGIONS":"euw,default","NEVR_GUILDS":"42","NEVR_TICK_RATE":"500","NEVR_VERSION":"v6.16.5","NEVR_DISCORD_ID":"7","NEVR_PASSWORD":"secret"}`
	var got map[string]any
	image := pcfg.ImageRepo + ":2.3.1"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/application/servers", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"attributes":{"id":1,"uuid":"s-1","identifier":"abc","name":"Echo VR 1","egg":5,
			"container":{"image":"` + image + `","startup_command":"evr-supervisor","environment":` + env + `}}}],"meta":{"pagination":{"total_pages":1}}}`))
	})
	mux.HandleFunc("PATCH /api/application/servers/1/startup", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("GET /api/application/eggs", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"attributes":{"id":5,"name":"Echo VR (nevr-runtime)"}}]}`))
	})
	mux.HandleFunc("POST /api/application/eggs/import", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg := pcfg.New()
	cfg.Panel.URL, cfg.Panel.Kind, cfg.Panel.EggID, cfg.Panel.WingsData = srv.URL, "pelican", 5, t.TempDir()
	a := &App{Dir: t.TempDir(), Cfg: cfg, Secrets: pcfg.Secrets{}}
	ctx := context.Background()

	if err := a.keepOldSettings(ctx); err != nil {
		t.Fatal(err)
	}
	kept, _ := os.ReadFile(filepath.Join(a.Dir, oldSettingsFile))
	if !strings.Contains(string(kept), "euw") {
		t.Errorf("kept %s", kept)
	}
	if fi, err := os.Stat(filepath.Join(a.Dir, oldSettingsFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the kept password is readable by others: %v %v", fi, err)
	}
	// The panel refuses the egg: setup stops, and the servers stay as they are.
	if err := a.syncEgg(ctx, func(string, string) {}); err == nil || got != nil {
		t.Errorf("a refused egg: %v, server changed: %v", err, got)
	}
	env = `{"EVR_REGIONS":"","EVR_TICK_RATE":"120"}` // after the import
	if err := a.keepOldSettings(ctx); err != nil {   // setup run again
		t.Fatal(err)
	}
	if err := a.syncServers(ctx, func(string, string) {}); err != nil {
		t.Fatal(err)
	}
	e, _ := got["environment"].(map[string]any)
	if e["EVR_REGIONS"] != "euw,default" || e["EVR_GUILDS"] != "42" || e["EVR_TICK_RATE"] != "240" || e["EVR_VERSION"] != "current" {
		t.Errorf("env %v", e)
	}
	if got["image"] != cfg.Image {
		t.Errorf("image %v, want %s", got["image"], cfg.Image)
	}
	if _, err := os.Stat(filepath.Join(a.Dir, oldSettingsFile)); !os.IsNotExist(err) {
		t.Error("the kept settings stay after they were given back")
	}
}
