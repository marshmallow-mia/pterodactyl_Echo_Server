package tui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/echors"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/legacy"
	ui "github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/tui"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/update"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/agent"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/core"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/egg"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/panelinstall"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

type (
	runtimesMsg struct {
		list     []echors.Installed
		releases []echors.Release // GitHub's, for the version picker; nil offline
		err      error
		channels []string          // stable first
		versions map[string]string // channel → version
	}
	legacyMsg struct {
		list []core.LegacyServer
		err  error
	}
	legacyScanMsg []core.LegacyServer
)

// Account screen.

func (m *Model) openAccount() tea.Cmd {
	m.screen, m.account = scrAccount, nil
	return m.loadAccount()
}

func (m *Model) loadAccount() tea.Cmd {
	app := m.App
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.Ctx, 20*time.Second)
		defer cancel()
		info := &accountInfo{}
		if app.Secrets.Account().Password == "" {
			info.servers, info.err = app.SignIns(ctx)
			return accountMsg(info)
		}
		info.discordID = app.Secrets.Account().DiscordID
		info.username, info.err = core.CheckAccount(ctx, app.Secrets.Account())
		return accountMsg(info)
	}
}

func (m *Model) updateAccount(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch k.String() {
	case "esc", "q":
		m.screen = scrDashboard
		return m, m.LoadServers()
	case "r":
		return m, m.openAccount()
	case "p":
		return m, m.accountForm()
	}
	return m, nil
}

// accountForm asks for the account and stores it once EchoVRCE takes it.
func (m *Model) accountForm() tea.Cmd {
	app := m.App
	acc := auth.Account{DiscordID: app.Secrets.Account().DiscordID}
	return m.ShowForm(huh.NewForm(accountGroup(&acc, false)), func() tea.Cmd {
		return m.Run("Signing in", func(ctx context.Context, say func(string)) error {
			_, err := app.SetAccount(ctx, acc, say)
			return err
		}, func() tea.Cmd { return m.openAccount() })
	})
}

func (m *Model) renderAccount() string {
	var b strings.Builder
	b.WriteString(m.header() + "  " + ui.Bold.Render("EchoVRCE account") + "\n\n")
	switch a := m.account; {
	case a == nil:
		b.WriteString(m.spin.View() + " asking EchoVRCE …\n")
	case a.err != nil:
		b.WriteString(ui.Error.Render(m.wrap(a.err.Error(), 0)) + "\n")
	case a.discordID == "":
		if len(a.servers) == 0 {
			b.WriteString("No servers yet.\n")
		}
		for _, s := range a.servers {
			style := ui.Warning
			if s.SignedIn {
				style = ui.Success
			}
			b.WriteString(ui.Bold.Render(s.Server) + "  " + style.Render(s.Text()) + "\n")
		}
	default:
		b.WriteString(ui.Success.Render("signed in as "+a.username) + ui.Subtle.Render("  Discord ID "+a.discordID) + "\n")
	}
	b.WriteString("\n" + ui.Subtle.Render(m.wrap("How it works: "+core.SignInNote+".", 0)) + "\n")
	return b.String() + m.footer(ui.K("p", "use a password"), ui.K("r", "check again"), ui.K("esc", "back"))
}

// The "more" menu.

func (m *Model) menu() tea.Cmd {
	choice := "updates"
	opts := []huh.Option[string]{
		huh.NewOption("Updates (evr-ptero, Echo-RS, panel, Wings)", "updates"),
		huh.NewOption("Echo-RS versions", "runtime"),
		huh.NewOption("Discord alerts and the background service", "alerts"),
		huh.NewOption("EchoVRCE account", "account"),
		huh.NewOption("Move servers from an old Echo egg", "migrate"),
		huh.NewOption("Panel connection", "panel"),
		huh.NewOption("Panel admin login and password", "login"),
		huh.NewOption("Re-run the panel setup (egg, mount, allocations, Echo-RS)", "setup"),
		huh.NewOption("Write the egg files", "egg"),
	}
	if m.App.Cfg.Panel.Local {
		opts = append(opts, huh.NewOption("Uninstall the panel from this host", "uninstall"))
	}
	f := huh.NewForm(huh.NewGroup(huh.NewSelect[string]().Title("What do you want to do?").Options(opts...).Value(&choice)).Title("More"))
	return m.ShowForm(f, func() tea.Cmd {
		switch choice {
		case "updates":
			return m.openUpdates()
		case "runtime":
			return m.openRuntime()
		case "alerts":
			return m.alertsForm()
		case "account":
			return m.openAccount()
		case "migrate":
			return m.loadLegacy()
		case "panel":
			m.showPanelInfo()
			return nil
		case "login":
			return m.panelLoginForm()
		case "setup":
			return m.rerunSetup()
		case "egg":
			return m.writeEggs()
		case "uninstall":
			return m.uninstallForm()
		}
		return nil
	})
}

func (m *Model) rerunSetup() tea.Cmd {
	return m.Run("Re-running panel setup", func(ctx context.Context, say func(string)) error {
		app, err := core.Setup(ctx, m.Dir, core.SetupOptions{}, func(step, detail string) { say(step + ": " + detail) })
		if err == nil {
			m.App = app
		}
		return err
	}, nil)
}

func (m *Model) showPanelInfo() {
	c, cfg := m.App.Cfg.Panel, m.App.Cfg
	var b strings.Builder
	row := func(k, v string) { fmt.Fprintf(&b, "  %-14s %s\n", k, v) }
	row("Panel", fmt.Sprintf("%s (%s)", c.URL, c.Kind))
	if c.APIURL != "" {
		row("API from here", c.APIURL)
	}
	row("On this host", fmt.Sprint(c.Local))
	row("Node", fmt.Sprintf("#%d", c.NodeID))
	row("Egg", fmt.Sprintf("#%d (nest %q)", c.EggID, c.Nest))
	row("Mounts", fmt.Sprint(c.MountIDs))
	row("Owner", fmt.Sprintf("user #%d", c.OwnerID))
	row("Game ports", fmt.Sprintf("on %s from %d (alias %s)", orDash(c.BindIP), pcfg.FirstPort, orDash(c.Alias)))
	row("Echo-RS", cfg.StoreDir())
	row("Image", cfg.Image)
	row("Config", filepath.Join(m.Dir, "config.yaml"))
	if email, _, _ := panelinstall.AdminLogin(); email != "" {
		row("Panel login", email+" (More → Panel admin login and password)")
	}
	if m.App.Secrets[pcfg.SecretClientKey] == "" {
		b.WriteString("\n" + ui.Warning.Render("No admin account API key: servers cannot be started or show their console from here.") + "\n")
	}
	m.screen, m.infoTitle, m.infoText = scrInfo, "panel", b.String()
}

func (m *Model) writeEggs() tea.Cmd {
	image := m.App.Cfg.Image
	return m.Run("Writing the egg files", func(ctx context.Context, say func(string)) error {
		return writeEggFiles(image, say)
	}, nil)
}

// writeEggFiles writes both egg formats into the working directory.
func writeEggFiles(image string, say func(string)) error {
	wd, _ := os.Getwd()
	for _, fm := range []string{"ptdl", "plcn"} {
		b, err := egg.Render(fm, egg.Spec{Image: image, Version: core.Version})
		if err != nil {
			return err
		}
		name := map[string]string{"ptdl": "egg-echovr.json", "plcn": "egg-echovr.yaml"}[fm]
		if err := os.WriteFile(filepath.Join(wd, name), append(b, '\n'), 0o644); err != nil {
			return err
		}
		say("wrote " + filepath.Join(wd, name))
	}
	say("Import the .json in Pterodactyl (Admin → Nests → Import Egg) or the .yaml in Pelican (Eggs → Import).")
	return nil
}

// Runtime screen.

func (m *Model) openRuntime() tea.Cmd {
	m.screen, m.runtimes = scrRuntime, nil
	return m.loadRuntimes()
}

func (m *Model) loadRuntimes() tea.Cmd {
	st, app, ctx := m.App.Store(), m.App, m.Ctx
	return func() tea.Msg {
		list, err := st.List()
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		names, versions, _ := app.Channels(cctx)
		rels, _ := (&echors.Client{}).List(cctx)
		return runtimesMsg{list: list, releases: rels, err: err, channels: names, versions: versions}
	}
}

func (m *Model) refreshRuntimes() {
	st := m.App.Store()
	cur, prev := st.Current(), st.Previous()
	rows := make([]table.Row, 0, len(m.runtimes))
	for _, r := range m.runtimes {
		state := "installed"
		switch r.Tag {
		case cur:
			state = "● current"
		case prev:
			state = "previous"
		}
		note := ""
		if r.Bad != "" {
			note = "rollout failed: " + r.Bad
		}
		rows = append(rows, table.Row{r.Tag, state, r.InstalledAt.Local().Format(time.DateOnly), note})
	}
	m.rtTable.SetRows(rows)
}

func (m *Model) policy() update.Policy {
	return m.App.Policy()
}

func (m *Model) updateRuntime(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		var cmd tea.Cmd
		m.rtTable, cmd = m.rtTable.Update(msg)
		return m, cmd
	}
	app := m.App
	var sel *echors.Installed
	if i := m.rtTable.Cursor(); i >= 0 && i < len(m.runtimes) {
		sel = &m.runtimes[i]
	}
	reload := func() tea.Cmd { m.screen = scrRuntime; return m.loadRuntimes() }
	switch k.String() {
	case "esc", "q":
		m.screen = scrDashboard
		return m, m.LoadServers()
	case "enter":
		if sel == nil {
			return m, nil
		}
		tag := sel.Tag
		m.ask("Keep the servers on "+tag+"? They switch once nobody plays on them and stay on it until you pick a channel again.", func() tea.Cmd {
			return m.stayOn(tag, false)
		})
	case "b":
		prev := app.Store().Previous()
		if prev == "" {
			m.flash, m.flashBad = "no previous version to roll back to", true
			return m, nil
		}
		return m, m.stayOn(prev, true)
	case "x":
		if sel == nil {
			return m, nil
		}
		tag := sel.Tag
		m.ask("Delete "+tag+" from the node?", func() tea.Cmd {
			if err := app.Store().Remove(tag); err != nil {
				m.flash, m.flashBad = err.Error(), true
			} else {
				m.flash, m.flashBad = tag+" deleted", false
			}
			return m.loadRuntimes()
		})
	case "u":
		pol := m.policy()
		return m, m.Run("Checking for a newer Echo-RS", func(ctx context.Context, say func(string)) error {
			cur, target, available, err := agent.Updater(app, nil).Check(ctx, pol)
			if err != nil {
				return err
			}
			if !available {
				say("up to date (" + cur + ")")
				return nil
			}
			say(fmt.Sprintf("%s is available (current %s): trying it on an idle server first", target.Tag, cur))
			res, err := agent.Updater(app, say).Run(ctx, pol)
			if err != nil {
				return err
			}
			say(fmt.Sprintf("%s: %s → %s %s", res.Action, res.From, res.To, res.Detail))
			return nil
		}, reload)
	case "m":
		if sel == nil || sel.Bad == "" {
			return m, nil
		}
		if err := app.Store().Unmark(sel.Tag); err != nil {
			m.flash, m.flashBad = err.Error(), true
		} else {
			m.flash, m.flashBad = sel.Tag+" may be used again (enter uses it)", false
		}
		return m, m.loadRuntimes()
	case "c":
		return m, m.channelForm()
	}
	var cmd tea.Cmd
	m.rtTable, cmd = m.rtTable.Update(msg)
	return m, cmd
}

func (m *Model) channelForm() tea.Cmd {
	app := m.App
	channel, pinned := app.Cfg.Runtime.Channel, app.Cfg.Runtime.Pinned
	auto := app.Cfg.Updates.Runtime == "auto"
	var chOpts []huh.Option[string]
	for _, n := range []string{echors.Stable, echors.Beta} {
		label := n
		if v := m.chVersions[n]; v != "" {
			label += ": Echo-RS " + v
		}
		chOpts = append(chOpts, huh.NewOption(label, n))
	}
	chOpts = append(chOpts, huh.NewOption("one version: stay on it", "pinned"))
	current := app.Store().Current()
	if pinned == "" {
		pinned = current
	}
	var verOpts []huh.Option[string]
	tags := echors.Pickable(m.releases, m.runtimes)
	if pinned != "" && !slices.Contains(tags, pinned) {
		tags = append([]string{pinned}, tags...)
	}
	for _, t := range tags {
		verOpts = append(verOpts, huh.NewOption(echors.PickLabel(t, m.chVersions, current), t))
	}
	f := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Title("Echo-RS channel").Description("stable: full releases. beta: pre-releases too.").Options(chOpts...).Value(&channel),
			huh.NewConfirm().Title("Update automatically?").Description("Needs the background service (More → Discord alerts and the background service).").Value(&auto),
		).Title("Echo-RS updates"),
		huh.NewGroup(
			huh.NewSelect[string]().Title("Version").Description("The servers stay on it until you pick a channel again.").Options(verOpts...).Value(&pinned),
		).WithHideFunc(func() bool { return channel != "pinned" }),
	)
	return m.ShowForm(f, func() tea.Cmd {
		app.Cfg.Updates.Runtime = "notify"
		if auto {
			app.Cfg.Updates.Runtime = "auto"
		}
		versions := m.chVersions
		return m.Run("Saving the Echo-RS settings", func(ctx context.Context, say func(string)) error {
			var err error
			if channel == "pinned" {
				if _, gerr := app.Store().Get(pinned); gerr != nil {
					say("downloading and verifying " + pinned)
				}
				err = app.StayOn(ctx, pinned)
			} else {
				err = app.SetRuntimePolicy(channel, "")
			}
			if err != nil {
				return err
			}
			say("Echo-RS: " + app.RuntimePolicyText(versions))
			return app.ApplyRuntime(ctx, say)
		}, func() tea.Cmd { m.screen = scrRuntime; return m.loadRuntimes() })
	})
}

// stayOn keeps the servers on tag (core.App.StayOn): installs it if
// needed, makes it current, pins the policy to it and restarts idle servers.
func (m *Model) stayOn(tag string, rollback bool) tea.Cmd {
	app := m.App
	title := "Staying on Echo-RS " + tag
	if rollback {
		title = "Rolling back to Echo-RS " + tag
	}
	return m.Run(title, func(ctx context.Context, say func(string)) error {
		if _, err := app.Store().Get(tag); err != nil {
			say("downloading and verifying " + tag)
		}
		if err := app.StayOn(ctx, tag); err != nil {
			return err
		}
		say("now current: servers switch to it once nobody plays on them")
		say("they stay on it until you pick a channel again (c)")
		return app.ApplyRuntime(ctx, say)
	}, func() tea.Cmd { m.screen = scrRuntime; return m.loadRuntimes() })
}

func (m *Model) renderRuntime() string {
	policy := m.App.RuntimePolicyText(m.chVersions)
	switch {
	case m.App.Cfg.Updates.Runtime == "auto" && agent.ServiceInstalled():
		policy += "; the background service rolls updates out automatically."
	case m.App.Cfg.Updates.Runtime == "auto":
		policy += "; automatic updates need the background service (More → Discord alerts and the background service)."
	default:
		policy += "; automatic updates are off."
	}
	body := m.rtTable.View()
	switch {
	case m.runtimes == nil:
		body = m.spin.View() + " loading …"
	case len(m.runtimes) == 0:
		body = ui.Subtle.Render("No version installed yet: re-run the panel setup (More) to install one.")
	}
	return m.header() + "  " + ui.Bold.Render("Echo-RS") + "\n\n" + body + "\n\n" + ui.Subtle.Render(m.wrap(policy, 0)) + "\n" +
		ui.Subtle.Render("Servers pick up a new current version once nobody plays on them, so no match is cut short.") + "\n" +
		m.footer(ui.K("enter", "stay on this version"), ui.K("b", "roll back and stay"), ui.K("x", "delete"), ui.K("m", "allow a failed one again"), ui.K("u", "check for updates"), ui.K("c", "update settings"), ui.K("esc", "back"))
}

// Alerts and the background service.

func (m *Model) alertsForm() tea.Cmd {
	app := m.App
	webhook, service := app.Secrets[pcfg.SecretWebhook], agent.ServiceInstalled()
	oldHook, oldService := webhook, service
	f := huh.NewForm(huh.NewGroup(
		huh.NewNote().Title("Background service").Description("Runs on this host: Prometheus metrics on "+orDash(app.Cfg.Metrics.Listen)+
			", Discord alerts when a server fails, keeps restarting or recovers, and automatic updates."),
		huh.NewConfirm().Title("Run the background service?").Value(&service),
		huh.NewInput().Title("Discord webhook URL").Description("Server Settings → Integrations → Webhooks. Empty turns alerts off. A test message is sent.").Value(&webhook).
			Validate(func(s string) error {
				if s == "" || strings.HasPrefix(s, "https://") {
					return nil
				}
				return errors.New("a webhook URL starts with https://")
			}),
	).Title("Alerts and background service"))
	return m.ShowForm(f, func() tea.Cmd {
		webhook = strings.TrimSpace(webhook)
		return m.Run("Saving alerts and background service", func(ctx context.Context, say func(string)) error {
			if webhook != oldHook {
				if err := agent.SetWebhook(ctx, app, webhook); err != nil {
					return err
				}
				if webhook == "" {
					say("Discord alerts are off")
				} else {
					say("webhook saved; test message sent")
				}
			}
			switch {
			case service && (!oldService || webhook != oldHook):
				if err := agent.InstallService(m.Dir); err != nil {
					return err
				}
				say("background service evr-ptero-agent installed and running")
			case !service && oldService:
				if err := agent.RemoveService(); err != nil {
					return err
				}
				say("background service removed")
			}
			return nil
		}, nil)
	})
}

// Migration from older Echo eggs.

func (m *Model) loadLegacy() tea.Cmd {
	app := m.App
	m.flash, m.flashBad = "looking for servers on other Echo eggs …", false
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.Ctx, 30*time.Second)
		defer cancel()
		list, err := app.LegacyServers(ctx)
		return legacyMsg{list, err}
	}
}

// scanLegacy looks for old-egg servers in the background, for the dashboard notice.
func (m *Model) scanLegacy() tea.Cmd {
	app := m.App
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.Ctx, 30*time.Second)
		defer cancel()
		list, err := app.LegacyServers(ctx)
		if err != nil {
			return legacyScanMsg(nil)
		}
		return legacyScanMsg(app.UnhiddenLegacy(list))
	}
}

func (m *Model) migrateForm(msg legacyMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		m.flash, m.flashBad = msg.err.Error(), true
		return nil
	case len(msg.list) == 0:
		m.flash, m.flashBad = "No servers on other Echo eggs found.", false
		return nil
	}
	m.flash = ""
	app := m.App
	var opts []huh.Option[string]
	for _, s := range msg.list {
		opts = append(opts, huh.NewOption(fmt.Sprintf("%s  (%s, egg %q, port %d)", s.Server.Name, s.Server.Identifier, s.EggName, s.Port), s.Server.Identifier).Selected(true))
	}
	var picked []string
	action := "move"
	first := huh.NewGroup(
		huh.NewMultiSelect[string]().Title("Servers to move to the Echo-RS egg").
			Description("Each runs Echo-RS on the same port, with your EchoVRCE account.").
			Options(opts...).Height(min(len(opts), 8)+4).Value(&picked).Validate(func(v []string) error {
			if len(v) == 0 && action == "move" {
				return errors.New("pick at least one server")
			}
			return nil
		}),
		huh.NewSelect[string]().Title("Move them now?").Options(
			huh.NewOption("Move now", "move"),
			huh.NewOption("Not now", "later"),
			huh.NewOption("Not now, and stop pointing at these servers on the dashboard", "hide"),
		).Value(&action),
	).Title("Move servers from an old Echo egg")
	notMoving := func() bool { return action != "move" }

	// How: recreate or keep, explained; the old logs; what to delete.
	mode := core.MigrateRecreate
	var modeOpts []huh.Option[string]
	explain := map[string]string{}
	for _, md := range core.MigrateModes {
		modeOpts = append(modeOpts, huh.NewOption(md.Title, md.Key))
		explain[md.Key] = md.Explain
	}
	files := app.FindLegacyFiles()
	logs := core.LogsMove
	var remove []string
	what := map[string]string{}
	var ropts []huh.Option[string]
	for _, r := range app.Removable(msg.list, files) {
		ropts = append(ropts, huh.NewOption(r.What, r.Key))
		what[r.Key] = r.What
	}
	how := []huh.Field{
		huh.NewSelect[string]().Title("How should they be moved?").Options(modeOpts...).Value(&mode).
			DescriptionFunc(func() string { return explain[mode] }, &mode),
	}
	if files.GameDir != "" {
		how = append(how, huh.NewSelect[string]().Title("Old logs ("+legacy.Size(files.LogsSize)+" in "+filepath.Join(files.GameDir, "logs")+")").Options(
			huh.NewOption("Move them to "+filepath.Join(app.Cfg.DataDir, legacy.V1LogsDir), core.LogsMove),
			huh.NewOption("Keep them in the old game folder", core.LogsKeep),
			huh.NewOption("Delete them", core.LogsDelete),
		).Value(&logs))
	}
	if len(ropts) > 0 {
		how = append(how, huh.NewMultiSelect[string]().Title("Also delete, once the servers are moved").
			Description("Nothing is deleted unless you pick it here.").Options(ropts...).Height(len(ropts)+5).Value(&remove).
			Validate(func(v []string) error {
				return core.MigrateOptions{Mode: mode, Logs: logs, Remove: v}.Validate()
			}))
	}
	groups := []*huh.Group{
		first,
		huh.NewGroup(how...).Title("How").WithHideFunc(notMoving),
	}

	return m.ShowForm(huh.NewForm(groups...), func() tea.Cmd {
		switch action {
		case "later":
			m.flash, m.flashBad = "Not moved. m → Move servers from an old Echo egg when you are ready.", false
			return nil
		case "hide":
			if err := app.HideLegacy(msg.list); err != nil {
				m.flash, m.flashBad = err.Error(), true
				return nil
			}
			m.legacy = nil
			m.flash, m.flashBad = "Not moved. They stay under m → Move servers from an old Echo egg.", false
			return nil
		}
		want := map[string]bool{}
		for _, id := range picked {
			want[id] = true
		}
		var sel []core.LegacyServer
		for _, s := range msg.list {
			if want[s.Server.Identifier] {
				sel = append(sel, s)
			}
		}
		start := func(sure bool) tea.Cmd {
			cmd := m.Run(fmt.Sprintf("Moving %d server(s)", len(sel)), func(ctx context.Context, say func(string)) error {
				say("Sign-in: " + core.SignInNote + ".")
				say("")
				opts := core.MigrateOptions{Mode: mode, Logs: logs}
				if sure {
					opts.Remove = remove
				}
				return app.MigrateServers(ctx, sel, files, opts, say)
			}, func() tea.Cmd {
				// Until both answer, the dashboard says it is loading rather than "press a".
				m.legacy, m.serversLoaded, m.legacyChecked = nil, false, false
				return tea.Batch(m.LoadServers(), m.scanLegacy())
			})
			return cmd
		}
		if len(remove) == 0 {
			return start(false)
		}
		var items []string
		for _, k := range remove {
			items = append(items, what[k])
		}
		return m.confirmDelete(items, start)
	})
}

// confirmDelete asks once more before an old installation's parts are
// deleted; then runs with whether they may be.
func (m *Model) confirmDelete(items []string, then func(sure bool) tea.Cmd) tea.Cmd {
	sure := false
	f := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title("Delete these for sure, once the servers are moved?").
			Description("• " + strings.Join(items, "\n• ") + "\nThis cannot be undone.").
			Affirmative("Yes, delete them").Negative("No, keep them").Value(&sure),
	))
	return m.ShowForm(f, func() tea.Cmd { return then(sure) })
}

// Uninstall.

func (m *Model) uninstallForm() tea.Cmd {
	domain := m.App.Cfg.Panel.URL
	if u, err := url.Parse(domain); err == nil && u.Hostname() != "" {
		domain = u.Hostname()
	}
	var purge []string
	typed := ""
	f := huh.NewForm(huh.NewGroup(
		huh.NewNote().Title("Uninstall the panel").Description(ui.Error.Render("This deletes the panel, its database, Wings and every server's files on this host. It cannot be undone.")+
			"\nThe Echo-RS versions in "+m.App.Cfg.DataDir+" are kept."),
		huh.NewMultiSelect[string]().Title("Also remove").Options(
			huh.NewOption("PHP, MariaDB, Redis, nginx and certbot", "packages"),
			huh.NewOption("Docker with all containers and images", "docker"),
			huh.NewOption("TLS certificates (Let's Encrypt allows 5 duplicates a week)", "certificates"),
		).Height(5).Value(&purge),
		huh.NewInput().Title("Type "+domain+" to confirm").Value(&typed).Validate(func(s string) error {
			if strings.TrimSpace(s) != domain {
				return errors.New("type the panel's domain exactly, or press esc")
			}
			return nil
		}),
	).Title("Uninstall"))
	return m.ShowForm(f, func() tea.Cmd {
		var o panelinstall.UninstallOptions
		for _, p := range purge {
			switch p {
			case "packages":
				o.Packages = true
			case "docker":
				o.Docker = true
			case "certificates":
				o.Certificates = true
			}
		}
		return m.Run("Uninstalling the panel", func(ctx context.Context, say func(string)) error {
			return panelinstall.Uninstall(ctx, o, &panelinstall.Runner{Log: say})
		}, func() tea.Cmd { return tea.Quit })
	})
}

// Panel admin login.

func (m *Model) panelLoginForm() tea.Cmd {
	app := m.App
	email, user, stored := panelinstall.AdminLogin()
	action := "set"
	desc := "The panel was not installed by evr-ptero on this host, so its password is not known here.\nYou can still set a new one for a panel user."
	if email != "" {
		desc = fmt.Sprintf("Panel:    %s\nEmail:    %s\nUsername: %s", app.Cfg.Panel.URL, email, user)
	}
	opts := []huh.Option[string]{
		huh.NewOption("Set a new password", "set"),
		huh.NewOption("Generate a new password", "generate"),
	}
	if stored != "" {
		opts = append([]huh.Option[string]{huh.NewOption("Show the current password", "show")}, opts...)
		action = "show"
	}
	target, password, again := email, "", ""
	f := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().Title("Panel admin login").Description(desc),
			huh.NewSelect[string]().Title("What do you want to do?").Options(opts...).Value(&action),
		).Title("Panel login"),
		huh.NewGroup(
			huh.NewInput().Title("Panel user (email)").Description("Empty: the admin.").Value(&target),
			huh.NewInput().Title("New password").Description(fmt.Sprintf("At least %d characters.", core.MinPanelPassword)).EchoMode(huh.EchoModePassword).Value(&password).
				Validate(func(s string) error {
					if len(s) < core.MinPanelPassword {
						return fmt.Errorf("at least %d characters", core.MinPanelPassword)
					}
					return nil
				}),
			huh.NewInput().Title("New password again").EchoMode(huh.EchoModePassword).Value(&again).Validate(func(s string) error {
				if s != password {
					return errors.New("the passwords do not match")
				}
				return nil
			}),
		).WithHideFunc(func() bool { return action != "set" }),
		huh.NewGroup(
			huh.NewInput().Title("Panel user (email)").Description("Empty: the admin.").Value(&target),
		).WithHideFunc(func() bool { return action != "generate" }),
	)
	return m.ShowForm(f, func() tea.Cmd {
		if action == "show" {
			m.screen, m.infoTitle = scrInfo, "panel login"
			m.infoText = fmt.Sprintf("  Panel     %s\n  Email     %s\n  Username  %s\n  Password  %s\n\n", app.Cfg.Panel.URL, email, user, stored) +
				ui.Subtle.Render("  Kept in "+filepath.Join(m.Dir, "install.env")+" (root only). Change it here with More → Panel admin login and password.") + "\n"
			return nil
		}
		if action == "generate" {
			password = panelinstall.RandomPassword()
		}
		return m.Run("Changing the panel password", func(ctx context.Context, say func(string)) error {
			u, err := app.SetPanelPassword(ctx, target, password)
			if err != nil {
				return err
			}
			if action == "generate" {
				say(fmt.Sprintf("New password for %s (%s): %s", u.Email, u.Username, password))
			} else {
				say(fmt.Sprintf("Password of %s (%s) changed.", u.Email, u.Username))
			}
			return nil
		}, nil)
	})
}
