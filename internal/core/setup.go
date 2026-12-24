package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/instance"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/egg"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/panel"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// SetupOptions connect evr-ptero to a panel and prepare it for Echo VR.
type SetupOptions struct {
	URL       string
	APIURL    string // where tools on this host reach the panel API (behind a proxy)
	AppKey    string // empty with a local Pterodactyl panel: created automatically
	ClientKey string // admin account key (power, console; Pterodactyl 2 egg/mount API)
	NodeID    int    // 0 picks this host's node (or the only node)
	BindIP    string // node address for allocations; empty uses existing allocations
	Alias     string // shown in the panel, usually the public IP
	Ports     int    // allocations to make sure exist from 6792
	DataDir   string
	Image     string
	OwnerID   int
	SkipFiles bool
	// Account is the EchoVRCE account the servers register with; empty keeps
	// the stored one.
	Account auth.Account
}

// WingsConfig is the part of Wings' config.yml evr-ptero reads.
type WingsConfig struct {
	UUID   string `yaml:"uuid"`
	Remote string `yaml:"remote"`
	System struct {
		Data string `yaml:"data"`
	} `yaml:"system"`
	AllowedMounts []string `yaml:"allowed_mounts"`
}

// ReadWingsConfig reads the local Wings config (Pterodactyl or Pelican).
func ReadWingsConfig() (WingsConfig, string, error) {
	var wc WingsConfig
	for _, p := range []string{"/etc/pterodactyl/config.yml", "/etc/pelican/config.yml"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		return wc, p, yaml.Unmarshal(b, &wc)
	}
	return wc, "", os.ErrNotExist
}

// Setup prepares the panel: API keys, node, Echo-RS, egg, mount and
// allocations. Every step checks what already exists, so it can be re-run.
func Setup(ctx context.Context, dir string, o SetupOptions, say func(step, detail string)) (*App, error) {
	if say == nil {
		say = func(string, string) {}
	}
	cfg, err := pcfg.Load(dir)
	if errors.Is(err, pcfg.ErrNotInitialized) {
		cfg, err = pcfg.New(), nil
	}
	if err != nil {
		return nil, err
	}
	sec, err := pcfg.LoadSecrets(dir)
	if err != nil {
		return nil, err
	}
	a := &App{Dir: dir, Cfg: cfg, Secrets: sec}
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&cfg.DataDir, o.DataDir)
	set(&cfg.Image, o.Image)
	set(&cfg.Panel.BindIP, o.BindIP)
	set(&cfg.Panel.Alias, o.Alias)
	if o.AppKey != "" {
		sec[pcfg.SecretAppKey] = o.AppKey
	}
	if o.ClientKey != "" {
		sec[pcfg.SecretClientKey] = o.ClientKey
	}
	if o.Account != (auth.Account{}) {
		if err := o.Account.Validate(); err != nil {
			return nil, err
		}
		sec.SetAccount(o.Account)
	}

	// Panel URL and keys.
	local, isLocal := panel.DetectLocal()
	if o.URL == "" && cfg.Panel.URL == "" {
		// Wings' remote is the address that demonstrably works from this node;
		// APP_URL can point at a port only reachable from outside (NAT).
		if wc, _, err := ReadWingsConfig(); err == nil && wc.Remote != "" {
			o.URL = wc.Remote
		} else if isLocal {
			if url, err := localPanelURL(local.Dir); err == nil {
				o.URL = url
			}
		}
	}
	set(&cfg.Panel.URL, strings.TrimRight(o.URL, "/"))
	set(&cfg.Panel.APIURL, strings.TrimRight(o.APIURL, "/"))
	if cfg.Panel.URL == "" {
		return nil, errors.New("panel URL is required")
	}
	cfg.Panel.Local = isLocal
	if cfg.Panel.BindIP == "" && isLocal {
		cfg.Panel.BindIP = MainIP()
	}
	if isLocal {
		a.local = local
		say("Panel", fmt.Sprintf("found %s in %s on this host", local.Kind, local.Dir))
		if sec[pcfg.SecretAppKey] == "" || sec[pcfg.SecretClientKey] == "" {
			admin, err := local.AdminUserID(ctx)
			if err != nil {
				return nil, err
			}
			if sec[pcfg.SecretAppKey] == "" {
				if sec[pcfg.SecretAppKey], err = local.CreateAPIKey(ctx, admin, true, "evr-ptero"); err != nil {
					return nil, fmt.Errorf("creating an application API key: %w", err)
				}
				say("Panel", "created an application API key (memo: evr-ptero)")
			}
			if sec[pcfg.SecretClientKey] == "" {
				if sec[pcfg.SecretClientKey], err = local.CreateAPIKey(ctx, admin, false, "evr-ptero"); err != nil {
					return nil, fmt.Errorf("creating an account API key: %w", err)
				}
				say("Panel", "created an account API key for the admin user (memo: evr-ptero)")
			}
			if err := sec.Save(dir); err != nil { // keep the keys even if a later step fails
				return nil, err
			}
		}
	}
	if sec[pcfg.SecretAppKey] == "" {
		return nil, errors.New("an application API key is required (Admin → Application API)")
	}
	p := a.Panel()
	kind, err := p.Detect(ctx)
	if err != nil {
		return nil, err
	}
	cfg.Panel.Kind, p.Kind = kind, kind
	if local != nil && local.Kind != kind {
		local.Kind = kind
	}
	say("Panel", fmt.Sprintf("%s at %s", kind, cfg.Panel.URL))

	// Node.
	nodes, err := p.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	wc, _, wcErr := ReadWingsConfig()
	if wcErr == nil && wc.System.Data != "" {
		cfg.Panel.WingsData = wc.System.Data
	}
	switch {
	case o.NodeID != 0:
		cfg.Panel.NodeID = o.NodeID
	case cfg.Panel.NodeID != 0:
	default:
		for _, n := range nodes {
			if wcErr == nil && n.UUID == wc.UUID {
				cfg.Panel.NodeID = n.ID
			}
		}
		if cfg.Panel.NodeID == 0 && len(nodes) == 1 {
			cfg.Panel.NodeID = nodes[0].ID
		}
	}
	var node panel.Node
	for _, n := range nodes {
		if n.ID == cfg.Panel.NodeID {
			node = n
		}
	}
	if node.ID == 0 {
		var names []string
		for _, n := range nodes {
			names = append(names, fmt.Sprintf("%d (%s)", n.ID, n.Name))
		}
		return nil, fmt.Errorf("pick a node with --node: %s", strings.Join(names, ", "))
	}
	say("Node", fmt.Sprintf("%s (#%d, %s)", node.Name, node.ID, node.FQDN))

	// Owner of new servers.
	if o.OwnerID != 0 {
		cfg.Panel.OwnerID = o.OwnerID
	}
	if cfg.Panel.OwnerID == 0 {
		users, err := p.Users(ctx)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			if u.RootAdmin {
				cfg.Panel.OwnerID = u.ID
				break
			}
		}
	}

	// Echo-RS on the node.
	if !o.SkipFiles {
		if err := a.EnsureRuntime(ctx, say); err != nil {
			return a, err
		}
	}

	// Egg. Importing it drops the variables of 2.x's egg, and with them the
	// servers' regions and guilds, so those are written down first.
	if err := a.keepOldSettings(ctx); err != nil {
		return a, err
	}
	if err := a.syncEgg(ctx, say); err != nil {
		return a, err
	}
	if err := a.syncServers(ctx, say); err != nil {
		return a, err
	}
	a.syncPlugin(ctx, say)

	// Mount.
	if err := a.syncMount(ctx, node, say); err != nil {
		return a, err
	}

	// Allocations.
	if o.Ports > 0 && cfg.Panel.BindIP != "" {
		if err := a.ensureAllocations(ctx, o.Ports, say); err != nil {
			return a, err
		}
	}
	if err := a.Save(); err != nil {
		return a, err
	}
	say("Done", "panel ready for Echo VR servers")
	return a, nil
}

func localPanelURL(dir string) (string, error) {
	b, err := os.ReadFile(dir + "/.env")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "APP_URL="); ok {
			return strings.Trim(v, `"' `), nil
		}
	}
	return "", errors.New("no APP_URL")
}

// syncEgg imports the egg, or updates it in place.
func (a *App) syncEgg(ctx context.Context, say func(string, string)) error {
	p := a.Panel()
	format := "ptdl"
	if a.Cfg.Panel.Kind == panel.Pelican {
		format = "plcn"
	}
	data, err := egg.Render(format, a.EggSpec())
	if err != nil {
		return err
	}
	if l := a.Local(); l != nil && a.Cfg.Panel.Kind == panel.Pterodactyl1 {
		id, err := l.ImportEgg(ctx, a.Cfg.Panel.Nest, egg.Names, data)
		if err != nil {
			return fmt.Errorf("importing the egg: %w", err)
		}
		a.Cfg.Panel.EggID = id
		say("Egg", fmt.Sprintf("%q is egg #%d in nest %q", egg.Name, id, a.Cfg.Panel.Nest))
		return nil
	}
	existing, found, err := p.FindEgg(ctx, egg.Names...)
	if err != nil {
		return err
	}
	var upd *panel.Egg
	if found {
		upd = &existing
	}
	imported, err := p.ImportEgg(ctx, data, upd)
	if err != nil {
		if found {
			if kept, kerr := a.oldSettings(); kerr != nil || len(kept) > 0 {
				// Moving 2.x's servers now would empty them: the old egg has none of the new variables.
				return fmt.Errorf("the panel did not take the new egg, so the servers stay as they are: %w\nImport egg/%s over egg #%d in the panel, then run setup again: the servers' settings are kept", err, eggFile(format), existing.ID)
			}
			a.Cfg.Panel.EggID = existing.ID
			say("Egg", fmt.Sprintf("could not update egg #%d automatically (%v); re-import egg/%s by hand", existing.ID, err, eggFile(format)))
			return nil
		}
		return fmt.Errorf("%w\nImport egg/%s in the panel, then run setup again", err, eggFile(format))
	}
	if imported.ID == 0 && found {
		imported.ID = existing.ID
	}
	if imported.ID == 0 {
		if e, ok, _ := p.FindEgg(ctx, egg.Name); ok {
			imported = e
		}
	}
	a.Cfg.Panel.EggID = imported.ID
	say("Egg", fmt.Sprintf("%q is egg #%d", egg.Name, imported.ID))
	return nil
}

// oldSettingsFile keeps the settings of 2.x servers while their egg changes.
// Only root can read it: it can hold a server's password.
const oldSettingsFile = "servers-2.x.json"

// oldServer is what a server of 2.x keeps.
type oldServer struct {
	Settings instance.Settings
	Account  auth.Account
}

// keepOldSettings writes down the settings of the servers that still have the
// variables of 2.x's egg. syncServers gives them back, also when setup stopped
// in between and runs again.
func (a *App) keepOldSettings(ctx context.Context) error {
	if a.Cfg.Panel.EggID == 0 {
		return nil
	}
	all, err := a.Panel().Servers(ctx)
	if err != nil {
		return err
	}
	kept, err := a.oldSettings()
	if err != nil {
		return err
	}
	n := len(kept)
	for _, s := range all {
		env := s.Env()
		_, old := env["NEVR_TICK_RATE"]
		_, now := env["EVR_TICK_RATE"]
		if _, have := kept[s.UUID]; s.Egg == a.Cfg.Panel.EggID && old && !now && !have {
			kept[s.UUID] = oldServer{SettingsFromEnv(env), accountFromEnv(env)}
		}
	}
	if len(kept) == n {
		return nil
	}
	b, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(a.Dir, "."+oldSettingsFile)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(a.Dir, oldSettingsFile))
}

func (a *App) oldSettings() (map[string]oldServer, error) {
	kept := map[string]oldServer{}
	b, err := os.ReadFile(filepath.Join(a.Dir, oldSettingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return kept, nil
	} else if err != nil {
		return nil, err
	}
	return kept, json.Unmarshal(b, &kept)
}

// syncServers gives servers of 2.x their settings back on the new egg and
// moves servers on an older image of ours to the configured one, e.g. after
// evr-ptero was updated. Both take effect at a server's next restart. Servers
// with another image keep it.
func (a *App) syncServers(ctx context.Context, say func(string, string)) error {
	kept, err := a.oldSettings()
	if err != nil {
		return err
	}
	all, err := a.Panel().Servers(ctx)
	if err != nil {
		return err
	}
	moved := 0
	for _, s := range all {
		if s.Egg != a.Cfg.Panel.EggID {
			continue
		}
		img := s.Container.Image
		if strings.HasPrefix(img, pcfg.ImageRepo+":") {
			img = a.Cfg.Image
		}
		was, old := kept[s.UUID]
		if !old {
			if img == s.Container.Image {
				continue
			}
			was = oldServer{SettingsFromEnv(s.Env()), accountFromEnv(s.Env())}
		}
		if err := a.Panel().UpdateStartup(ctx, s, a.Cfg.Panel.EggID, img, Startup(s), a.Env(was.Settings, was.Account), true); err != nil {
			return fmt.Errorf("moving %s to %s: %w", s.Name, img, err)
		}
		moved++
	}
	if moved > 0 {
		say("Servers", fmt.Sprintf("%d server(s) moved to %s; it is used from their next restart", moved, a.Cfg.Image))
	}
	if err := os.Remove(filepath.Join(a.Dir, oldSettingsFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func eggFile(format string) string {
	if format == "plcn" {
		return "egg-echovr.yaml"
	}
	return "egg-echovr.json"
}

// syncMount creates the read-only mount with the node's Echo-RS versions,
// attaches it to the servers and removes the two mounts of 2.x.
func (a *App) syncMount(ctx context.Context, node panel.Node, say func(string, string)) error {
	const target = "/opt/echovr/echo-rs"
	name, src := pcfg.MountEchoRS, a.Cfg.StoreDir()
	l := a.Local()
	var id int
	if l != nil && a.Cfg.Panel.Kind == panel.Pterodactyl1 {
		var err error
		if id, err = l.EnsureMount(ctx, name, src, target, []int{a.Cfg.Panel.EggID}, []int{node.ID}); err != nil {
			return fmt.Errorf("mount %s: %w", name, err)
		}
	} else {
		mt, err := a.Panel().EnsureMount(ctx, name, src, target, []int{a.Cfg.Panel.EggID}, []int{node.ID})
		if err != nil {
			return fmt.Errorf("mount %s: %w\nCreate it in the panel (source %s, target %s, read-only), attach it to the egg and node, then run setup again", name, err, src, target)
		}
		id = mt.ID
	}
	a.Cfg.Panel.MountIDs = []int{id}
	say("Mount", fmt.Sprintf("%s: %s → %s (read-only)", name, src, target))
	// Allowed before it is attached: Wings refuses to start a server whose
	// mount isn't.
	changed, file, err := EnsureAllowedMounts([]string{src})
	switch {
	case err != nil && file == "":
		say("Mount", "Wings is not on this host: add "+src+" to allowed_mounts in its config.yml and restart it")
	case err != nil:
		return fmt.Errorf("updating %s: %w", file, err)
	case changed:
		say("Mount", "added "+src+" to allowed_mounts in "+file+" and restarted Wings (running servers keep running)")
	default:
		say("Mount", "Wings already allows it")
	}

	all, err := a.Panel().Servers(ctx)
	if err != nil {
		return err
	}
	for _, s := range all {
		if s.Egg != a.Cfg.Panel.EggID || (s.Node != 0 && s.Node != node.ID) {
			continue
		}
		if err := a.attachMount(ctx, s); err != nil {
			say("Mount", fmt.Sprintf("%s: not attached (%v); the server runs the Echo-RS version in its image", s.Name, err))
		}
	}
	// The mounts of 2.x would keep servers from starting once somebody deletes
	// the old folders. The folders themselves stay.
	if l != nil {
		_, gone, err := l.RemoveLegacy(ctx, nil, []string{filepath.Join(a.Cfg.DataDir, "game"), filepath.Join(a.Cfg.DataDir, "nevr")})
		if err != nil {
			say("Mount", fmt.Sprintf("the old mounts %s and %s could not be removed: %v", pcfg.OldMountGame, pcfg.OldMountNevr, err))
		}
		for _, m := range gone {
			say("Mount", "removed the old mount "+m+" from the panel (its files stay on the node)")
		}
	}
	return nil
}

func (a *App) ensureAllocations(ctx context.Context, n int, say func(string, string)) error {
	p := a.Panel()
	allocs, err := p.Allocations(ctx, a.Cfg.Panel.NodeID)
	if err != nil {
		return err
	}
	have := map[int]bool{}
	for _, al := range allocs {
		if al.IP == a.Cfg.Panel.BindIP {
			have[al.Port] = true
		}
	}
	var missing []string
	for port := pcfg.FirstPort; port < pcfg.FirstPort+n; port++ {
		if !have[port] {
			missing = append(missing, strconv.Itoa(port))
		}
	}
	if len(missing) == 0 {
		say("Allocations", fmt.Sprintf("%s:%d-%d exist", a.Cfg.Panel.BindIP, pcfg.FirstPort, pcfg.FirstPort+n-1))
		return nil
	}
	if err := p.CreateAllocations(ctx, a.Cfg.Panel.NodeID, a.Cfg.Panel.BindIP, a.Cfg.Panel.Alias, missing); err != nil {
		return err
	}
	say("Allocations", fmt.Sprintf("added %d port(s) on %s", len(missing), a.Cfg.Panel.BindIP))
	return nil
}

// MainIP returns the IPv4 address of the interface with the default route.
func MainIP() string {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n")[1:] {
		f := strings.Fields(l)
		if len(f) < 2 || f[1] != "00000000" {
			continue
		}
		ifc, err := net.InterfaceByName(f[0])
		if err != nil {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				return n.IP.String()
			}
		}
	}
	return ""
}
