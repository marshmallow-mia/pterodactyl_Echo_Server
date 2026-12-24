// Package core is evr-ptero's service layer, used by the CLI and the TUI.
package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/echors"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/instance"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/status"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/update"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/egg"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/panel"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// Version of evr-ptero, set by main.
var Version = "dev"

// Repo is evr-ptero's GitHub repository (releases, self-update).
const Repo = "marshmallow-mia/pterodactyl_Echo_Server"

// App bundles configuration and clients.
type App struct {
	Dir     string
	Cfg     *pcfg.Config
	Secrets pcfg.Secrets
	local   *panel.Local
}

// Open loads the configuration.
func Open(dir string) (*App, error) {
	cfg, err := pcfg.Load(dir)
	if err != nil {
		return nil, err
	}
	sec, err := pcfg.LoadSecrets(dir)
	if err != nil {
		return nil, err
	}
	a := &App{Dir: dir, Cfg: cfg, Secrets: sec}
	if cfg.Panel.Local {
		a.local, _ = panel.DetectLocal()
	}
	return a, nil
}

// Save writes config and secrets.
func (a *App) Save() error {
	if err := a.Cfg.Save(a.Dir); err != nil {
		return err
	}
	return a.Secrets.Save(a.Dir)
}

// Panel returns an API client.
func (a *App) Panel() *panel.Client {
	return &panel.Client{URL: a.Cfg.Panel.URL, APIURL: a.Cfg.Panel.APIURL, AppKey: a.Secrets[pcfg.SecretAppKey], ClientKey: a.Secrets[pcfg.SecretClientKey], Kind: a.Cfg.Panel.Kind}
}

// Local returns the on-host panel helper, if the panel runs here.
func (a *App) Local() *panel.Local { return a.local }

// Store is the node's Echo-RS versions.
func (a *App) Store() echors.Store { return echors.Store{Dir: a.Cfg.StoreDir()} }

// EnsureRuntime installs the Echo-RS release the policy names, if the node has
// none yet.
func (a *App) EnsureRuntime(ctx context.Context, say func(step, detail string)) error {
	st := a.Store()
	if err := os.MkdirAll(st.Dir, 0o755); err != nil {
		return err
	}
	if cur := st.Current(); cur != "" {
		say("Echo-RS", cur+" already installed")
		return chmodShared(st.Dir)
	}
	rel, err := (&update.Updater{}).Target(ctx, a.Policy())
	if err != nil {
		return err
	}
	say("Echo-RS", "installing "+rel.Tag)
	if _, err := st.Install(ctx, rel); err != nil {
		return err
	}
	if err := st.Use(rel.Tag); err != nil {
		return err
	}
	return chmodShared(st.Dir)
}

// chmodShared makes the shared tree readable by any container user.
func chmodShared(dir string) error {
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.Type()&os.ModeSymlink != 0 {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		mode := fi.Mode().Perm() | 0o044
		if d.IsDir() {
			mode |= 0o011
		}
		if mode != fi.Mode().Perm() {
			return os.Chmod(p, mode)
		}
		return nil
	})
}

// Server combines a panel server with what its supervisor reports.
type Server struct {
	Panel  panel.Server
	Port   int
	IP     string
	Status *status.Status
	Power  string // from the client API: running, offline, starting, stopping ("" if unknown)
}

// Startup is the startup command to keep when a server's image or variables
// change: its own (an admin may run e.g. "env EVR_EXTRA_ARGS=…
// evr-supervisor"), or the egg's when the panel reports none.
func Startup(s panel.Server) string { return orStr(s.Container.StartupCommand, "evr-supervisor") }

// Name of the server in the panel.
func (s Server) Name() string { return s.Panel.Name }

// State is a one-word summary.
func (s Server) State() string {
	switch {
	case s.Panel.Suspended:
		return "suspended"
	case s.Power == "offline" && !s.reporting():
		return "stopped"
	case s.Power == "starting" && (s.Status == nil || s.Status.State == status.StateStopped):
		return "starting"
	case s.Status == nil:
		if s.Power == "" {
			return "unknown"
		}
		return s.Power
	case s.Status.Stale(time.Now(), 15*time.Second):
		if s.Power == "running" || s.Power == "" {
			return "starting"
		}
		return s.Power
	}
	return string(s.Status.State)
}

// reporting is whether the server itself says that it runs. The panel's power
// state can be 20 seconds old, so right after a start it still says offline.
func (s Server) reporting() bool {
	return s.Status != nil && s.Status.State != status.StateStopped && time.Since(s.Status.UpdatedAt) < 20*time.Second
}

// Up reports whether the server's container runs. The panel says "starting" until
// the server is registered, so one that can't register stays there.
func (s Server) Up() bool { return s.Power == "running" || s.Power == "starting" || s.reporting() }

// Busy reports whether the server hosts a match (or is shutting down), so a
// restart now would drop players.
func (s Server) Busy() bool {
	return s.Status != nil && !s.Status.Stale(time.Now(), 15*time.Second) && !s.Status.State.Idle()
}

// Servers lists the panel servers that use the Echo VR egg.
func (a *App) Servers(ctx context.Context) ([]Server, error) {
	p := a.Panel()
	all, err := p.Servers(ctx)
	if err != nil {
		return nil, err
	}
	allocs := map[int]panel.Allocation{}
	if a.Cfg.Panel.NodeID != 0 {
		if list, err := p.Allocations(ctx, a.Cfg.Panel.NodeID); err == nil {
			for _, al := range list {
				allocs[al.ID] = al
			}
		}
	}
	var out []Server
	for _, s := range all {
		if s.Egg != a.Cfg.Panel.EggID {
			continue
		}
		sv := Server{Panel: s}
		if al, ok := allocs[s.Allocation]; ok {
			sv.Port, sv.IP = al.Port, al.IP
		}
		if st, err := status.Read(filepath.Join(a.Cfg.Panel.WingsData, s.UUID, status.FileName)); err == nil {
			sv.Status = &st
		}
		out = append(out, sv)
	}
	// Power states come from Wings, which answers slowly for servers that
	// are installing; ask for all of them at once, briefly.
	if a.Secrets[pcfg.SecretClientKey] != "" {
		var wg sync.WaitGroup
		for i := range out {
			wg.Add(1)
			go func(sv *Server) {
				defer wg.Done()
				rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
				defer cancel()
				if r, err := p.Resources(rctx, sv.Panel.Identifier); err == nil {
					sv.Power = r.State
				}
			}(&out[i])
		}
		wg.Wait()
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Port < out[j].Port || out[i].Port == out[j].Port && out[i].Name() < out[j].Name()
	})
	return out, nil
}

// Find returns a server by name, identifier, UUID or numeric ID.
func (a *App) Find(ctx context.Context, ref string) (Server, error) {
	all, err := a.Servers(ctx)
	if err != nil {
		return Server{}, err
	}
	for _, s := range all {
		if s.Panel.Name == ref || s.Panel.Identifier == ref || s.Panel.UUID == ref || strconv.Itoa(s.Panel.ID) == ref {
			return s, nil
		}
	}
	return Server{}, fmt.Errorf("no Echo VR server %q in the panel", ref)
}

// Env builds a server's egg variables from its settings. own is the account
// the server has already, such as one an admin entered in the panel; without
// one it gets evr-ptero's.
func (a *App) Env(set instance.Settings, own auth.Account) map[string]string {
	if own.Password == "" {
		own = a.Secrets.Account()
	}
	env := map[string]string{
		"EVR_REGIONS":       strings.Join(set.Regions, ","),
		"EVR_GUILDS":        strings.Join(set.Guilds, ","),
		"EVR_TICK_RATE":     strconv.Itoa(orInt(set.TickRate, instance.DefaultTickRate)),
		"EVR_VERSION":       orStr(set.Runtime, "current"),
		"EVR_ALLOCATE_ONLY": "0",
		"EVR_DISCORD_ID":    own.DiscordID,
		"EVR_PASSWORD":      own.Password,
		"EVR_LOG":           "default",
	}
	if set.AllocateOnly {
		env["EVR_ALLOCATE_ONLY"] = "1"
	}
	if set.LogAll {
		env["EVR_LOG"] = "all"
	}
	return env
}

// SettingsFromEnv reads a server's settings back from its egg variables. The
// variables of 2.x's nEVR egg are read too; its version isn't Echo-RS's.
func SettingsFromEnv(env map[string]string) instance.Settings {
	get := func(name string) string { return orStr(env["EVR_"+name], env["NEVR_"+name]) }
	split := func(s string) []string {
		var out []string
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	tick, _ := strconv.Atoi(get("TICK_RATE"))
	return instance.Settings{Regions: split(get("REGIONS")), Guilds: split(get("GUILDS")), TickRate: min(tick, instance.MaxTickRate),
		Runtime: env["EVR_VERSION"], AllocateOnly: env["EVR_ALLOCATE_ONLY"] == "1", LogAll: env["EVR_LOG"] == "all"}
}

func orInt(v, d int) int {
	if v == 0 {
		return d
	}
	return v
}

func orStr(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// serverSpec describes a new Echo VR server on the Echo VR egg.
func (a *App) serverSpec(name string, owner, allocation int, set instance.Settings) panel.ServerSpec {
	return panel.ServerSpec{
		Name: name, Description: "Echo VR dedicated server (Echo-RS), managed by evr-ptero",
		User: owner, Egg: a.Cfg.Panel.EggID, Image: a.Cfg.Image, Startup: "evr-supervisor",
		Env: a.Env(set, auth.Account{}), Allocation: allocation,
		MemoryMB: a.Cfg.Resources.MemoryMB, DiskMB: a.Cfg.Resources.DiskMB, CPU: a.Cfg.Resources.CPU,
		StartAfterInstall: false,
	}
}

// CreateServers creates n Echo VR servers on free allocations of the node.
func (a *App) CreateServers(ctx context.Context, n int, set instance.Settings, say func(string)) ([]panel.Server, error) {
	if a.Cfg.Panel.EggID == 0 || a.Cfg.Panel.NodeID == 0 {
		return nil, ErrNotSetUp
	}
	set = a.Cfg.Defaults.Merge(set)
	if err := set.Validate(); err != nil {
		return nil, err
	}
	p := a.Panel()
	existing, err := p.Servers(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, s := range existing {
		names[s.Name] = true
	}
	var created []panel.Server
	for i := 0; i < n; i++ {
		alloc, err := a.freeAllocation(ctx)
		if err != nil {
			return created, err
		}
		k := 1
		for names[fmt.Sprintf("Echo VR %d", k)] {
			k++
		}
		name := fmt.Sprintf("Echo VR %d", k)
		names[name] = true
		s, err := p.CreateServer(ctx, a.serverSpec(name, a.Cfg.Panel.OwnerID, alloc.ID, set))
		if err != nil {
			return created, fmt.Errorf("creating %s: %w", name, err)
		}
		if say != nil {
			say(fmt.Sprintf("created %s on port %d", name, alloc.Port))
		}
		created = append(created, s)
	}
	// Wait for the install step, then start. One failing does not leave the
	// others without their mount or start.
	var errs []error
	for _, s := range created {
		if err := a.startWhenInstalled(ctx, s, say); err != nil {
			if ctx.Err() != nil {
				return created, ctx.Err()
			}
			errs = append(errs, err)
			if say != nil {
				say(err.Error())
			}
		}
	}
	return created, errors.Join(errs...)
}

// attachMount gives a server the node's Echo-RS versions. Without the mount
// it runs the version in its image.
func (a *App) attachMount(ctx context.Context, s panel.Server) error {
	if len(a.Cfg.Panel.MountIDs) == 0 {
		return nil
	}
	if l := a.Local(); l != nil && l.Kind == panel.Pterodactyl1 {
		return l.AttachMount(ctx, s.ID, a.Cfg.Panel.MountIDs)
	}
	return a.Panel().AttachServerMounts(ctx, s.ID, a.Cfg.Panel.MountIDs)
}

// attachMountWhenInstalled attaches the mount, retrying while the server's
// install step runs: Pterodactyl 2 only attaches mounts to installed servers
// (harmless on the other panels).
func (a *App) attachMountWhenInstalled(ctx context.Context, s panel.Server) error {
	deadline := time.Now().Add(30 * time.Minute)
	for {
		err := a.attachMount(ctx, s)
		if err == nil {
			return nil
		}
		// Pterodactyl 2 answers 403 ("installation state") while installing.
		var ae *panel.APIError
		if !errors.As(err, &ae) || (ae.Status != 409 && ae.Status != 400 && ae.Status != 422 && ae.Status != 403) || time.Now().After(deadline) {
			return fmt.Errorf("%s: attaching the Echo-RS mount: %w", s.Name, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// retryWait is the pause between attempts to start a server.
var retryWait = 5 * time.Second

func (a *App) startWhenInstalled(ctx context.Context, s panel.Server, say func(string)) error {
	if err := a.attachMountWhenInstalled(ctx, s); err != nil {
		return err
	}
	if a.Secrets[pcfg.SecretClientKey] == "" {
		if say != nil {
			say(s.Name + ": start it in the panel (no account API key configured)")
		}
		return nil
	}
	p := a.Panel()
	deadline := time.Now().Add(30 * time.Minute)
	// The panel answers 500 (Pelican) or the request fails when it cannot
	// reach Wings for a moment; that is retried for a while only.
	unreachable := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		err := p.Power(ctx, s.Identifier, "start")
		if err == nil {
			if say != nil {
				say(s.Name + ": starting")
			}
			return nil
		}
		// 409 while the server is still installing; 502/504 while Wings is
		// busy, e.g. pulling the image on the first start.
		var ae *panel.APIError
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &ae) && (ae.Status == 409 || ae.Status == 502 || ae.Status == 504):
		case (!errors.As(err, &ae) || ae.Status == 500) && time.Now().Before(unreachable):
		default:
			return fmt.Errorf("%s: start: %w", s.Name, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryWait):
		}
	}
	return fmt.Errorf("%s did not finish installing", s.Name)
}

// freeAllocation returns an unassigned allocation on the node, creating the
// next port if none is free.
func (a *App) freeAllocation(ctx context.Context) (panel.Allocation, error) {
	p := a.Panel()
	allocs, err := p.Allocations(ctx, a.Cfg.Panel.NodeID)
	if err != nil {
		return panel.Allocation{}, err
	}
	used := map[int]bool{}
	sort.Slice(allocs, func(i, j int) bool { return allocs[i].Port < allocs[j].Port })
	for _, al := range allocs {
		if a.Cfg.Panel.BindIP != "" && al.IP != a.Cfg.Panel.BindIP {
			continue
		}
		used[al.Port] = true
		if !al.Assigned && al.Port >= pcfg.FirstPort && al.Port < pcfg.FirstPort+200 && a.portFree(al.IP, al.Port) {
			return al, nil
		}
	}
	if a.Cfg.Panel.BindIP == "" {
		return panel.Allocation{}, errors.New("no free allocation and no bind IP configured to create one")
	}
	port := pcfg.FirstPort
	for used[port] || !a.portFree(a.Cfg.Panel.BindIP, port) {
		port++
	}
	if err := p.CreateAllocations(ctx, a.Cfg.Panel.NodeID, a.Cfg.Panel.BindIP, a.Cfg.Panel.Alias, []string{strconv.Itoa(port)}); err != nil {
		return panel.Allocation{}, err
	}
	allocs, err = p.Allocations(ctx, a.Cfg.Panel.NodeID)
	if err != nil {
		return panel.Allocation{}, err
	}
	for _, al := range allocs {
		if al.Port == port && al.IP == a.Cfg.Panel.BindIP && !al.Assigned {
			return al, nil
		}
	}
	return panel.Allocation{}, fmt.Errorf("allocation %s:%d was not created", a.Cfg.Panel.BindIP, port)
}

// portFree reports whether ip:port/udp is unused on this host. Only checked
// when the panel's node is this host; otherwise assume it is free.
func (a *App) portFree(ip string, port int) bool {
	if !a.Cfg.Panel.Local {
		return true
	}
	c, err := net.ListenPacket("udp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// UpdateServer applies settings (merged over the server's current ones) and,
// if it is running, restarts it.
func (a *App) UpdateServer(ctx context.Context, s Server, change func(*instance.Settings), restart bool) error {
	set := SettingsFromEnv(s.Panel.Env())
	change(&set)
	if err := set.Validate(); err != nil {
		return err
	}
	p := a.Panel()
	if err := p.UpdateStartup(ctx, s.Panel, a.Cfg.Panel.EggID, orStr(s.Panel.Container.Image, a.Cfg.Image), Startup(s.Panel), a.Env(set, accountFromEnv(s.Panel.Env())), true); err != nil {
		return err
	}
	if restart && a.Secrets[pcfg.SecretClientKey] != "" && s.Up() {
		return p.Power(ctx, s.Panel.Identifier, "restart")
	}
	return nil
}

// Power sends a power signal.
func (a *App) Power(ctx context.Context, s Server, signal string) error {
	if signal == "start" || signal == "restart" {
		if err := a.prepare(ctx, s.Panel); err != nil {
			return err
		}
	}
	return a.Panel().Power(ctx, s.Panel.Identifier, signal)
}

// prepare gives a server that never ran the mount creating it should have
// attached. Creation can stop half-way (the panel losing Wings for a moment);
// starting the server then finishes the job.
func (a *App) prepare(ctx context.Context, s panel.Server) error {
	l := a.Local()
	if l == nil || len(a.Cfg.Panel.MountIDs) == 0 {
		return nil
	}
	if _, err := os.Stat(filepath.Join(a.Cfg.Panel.WingsData, s.UUID, status.FileName)); err == nil {
		return nil // it ran before
	}
	have, err := l.ServerMountIDs(ctx, s.ID)
	if err != nil {
		return fmt.Errorf("%s: checking its mounts: %w", s.Name, err)
	}
	for _, id := range a.Cfg.Panel.MountIDs {
		if !slices.Contains(have, id) {
			if err := a.attachMount(ctx, s); err != nil {
				return fmt.Errorf("%s: attaching the Echo-RS mount: %w", s.Name, err)
			}
			break
		}
	}
	return nil
}

// Delete removes a server from the panel.
func (a *App) Delete(ctx context.Context, s Server) error {
	return a.Panel().DeleteServer(ctx, s.Panel.ID, false)
}

// Console streams a server's console.
func (a *App) Console(ctx context.Context, s Server, line func(string)) error {
	return a.Panel().Console(ctx, s.Panel.Identifier, line)
}

// EggSpec returns the egg for the configured image.
func (a *App) EggSpec() egg.Spec { return egg.Spec{Image: a.Cfg.Image, Version: Version} }
