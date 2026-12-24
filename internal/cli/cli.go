// Package cli is evr-ptero's command line; the TUI calls the same core functions.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/auth"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/instance"
	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/status"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/core"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/egg"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/panelinstall"
	"github.com/marshmallow-mia/pterodactyl_Echo_Server/internal/pcfg"
)

// TUI is set by main.
var TUI func(ctx context.Context, dir string) error

type globals struct {
	dir  string
	json bool
	yes  bool
	out  io.Writer
}

// Execute runs the CLI.
func Execute(version string) int {
	core.Version = version
	pcfg.SetVersion(version)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	g := &globals{out: os.Stdout}
	root := &cobra.Command{
		Use:   "evr-ptero",
		Short: "Run Echo VR dedicated servers (Echo-RS) on Pterodactyl or Pelican",
		Long: `evr-ptero sets up Pterodactyl or Pelican for Echo VR servers and manages them:
the egg, servers, the EchoVRCE account, Echo-RS updates, alerts and metrics.

Run it without arguments for the interactive TUI. Nothing here is required:
you can import egg/egg-echovr.json yourself and manage everything in the panel.`,
		SilenceUsage: true, SilenceErrors: true, Version: version,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if TUI == nil || !term.IsTerminal(int(os.Stdout.Fd())) {
				return cmd.Help()
			}
			return TUI(cmd.Context(), g.dir)
		},
	}
	root.PersistentFlags().StringVar(&g.dir, "config-dir", pcfg.Dir(), "configuration directory")
	root.PersistentPreRun = func(*cobra.Command, []string) { panelinstall.SetStateDir(g.dir) }
	root.PersistentFlags().BoolVar(&g.json, "json", false, "print JSON")
	root.PersistentFlags().BoolVarP(&g.yes, "yes", "y", false, "do not ask for confirmation")
	root.AddCommand(initCmd(g), panelCmd(g), eggCmd(g), serverCmd(g), accountCmd(g), runtimeCmd(g), migrateCmd(g), agentCmd(g), updateCmd(g), postUpdateCmd(g))
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		if hint := hintFor(err); hint != "" {
			fmt.Fprintln(os.Stderr, hint)
		}
		return 1
	}
	return 0
}

func (g *globals) app() (*core.App, error) { return core.Open(g.dir) }

// hintFor names the command that fixes err; the TUI shows keys instead.
func hintFor(err error) string {
	switch {
	case errors.Is(err, pcfg.ErrNotInitialized):
		return "Set up with: evr-ptero (the wizard) or evr-ptero init --help"
	case errors.Is(err, core.ErrNotSetUp):
		return "Prepare the panel with: evr-ptero panel setup"
	}
	return ""
}

func (g *globals) say(f string, a ...any) {
	if !g.json {
		fmt.Fprintf(g.out, f+"\n", a...)
	}
}

func (g *globals) step(step, detail string) { g.say("[%s] %s", step, detail) }

func (g *globals) print(v any, text func(io.Writer)) error {
	if g.json || text == nil {
		enc := json.NewEncoder(g.out)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	text(g.out)
	return nil
}

func (g *globals) table(header string, rows [][]string) {
	tw := tabwriter.NewWriter(g.out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, header)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

func (g *globals) confirm(q string) bool {
	if g.yes {
		return true
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false
	}
	fmt.Fprintf(g.out, "%s [y/N] ", q)
	var a string
	fmt.Scanln(&a)
	return strings.EqualFold(a, "y") || strings.EqualFold(a, "yes")
}

func readSecret(prompt string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		return strings.TrimSpace(string(b)), err
	}
	fmt.Fprint(os.Stderr, prompt)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return strings.TrimSpace(string(b)), err
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func panelCmd(g *globals) *cobra.Command {
	cmd := &cobra.Command{Use: "panel", Short: "Connect to and prepare the panel"}
	var o core.SetupOptions
	var acc func() (auth.Account, error)
	setup := &cobra.Command{
		Use:   "setup",
		Short: "Prepare the panel: API keys, node, Echo-RS, egg, mount, allocations",
		Long: `Connects to the panel and prepares it for Echo VR servers. Safe to run again.

On the panel host with Pterodactyl 1.x, API keys are created automatically and
the egg and mount are installed directly. With a remote panel pass --app-key
(and --client-key for power and console); on Pterodactyl 1.x import the egg and
create the mount yourself when asked.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var err error
			if o.Account, err = acc(); err != nil {
				return err
			}
			_, err = core.Setup(cmd.Context(), g.dir, o, g.step)
			return err
		},
	}
	f := setup.Flags()
	f.StringVar(&o.URL, "url", "", "panel URL (default: APP_URL of a panel on this host)")
	f.StringVar(&o.AppKey, "app-key", "", "application API key")
	f.StringVar(&o.ClientKey, "client-key", "", "account API key of an admin (power and console)")
	f.IntVar(&o.NodeID, "node", 0, "node ID (default: this host's node)")
	f.StringVar(&o.BindIP, "bind-ip", "", "node IP to create allocations on")
	f.StringVar(&o.Alias, "alias", "", "allocation alias shown in the panel (e.g. the public IP)")
	f.IntVar(&o.Ports, "ports", 0, "make sure this many ports from 6792 are allocated")
	f.StringVar(&o.DataDir, "data-dir", "", "where the node keeps its Echo-RS versions (default /srv/echovr)")
	f.StringVar(&o.Image, "image", "", "server image (default "+pcfg.DefaultImage+")")
	f.IntVar(&o.OwnerID, "owner", 0, "panel user ID that owns new servers (default: first admin)")
	f.BoolVar(&o.SkipFiles, "skip-files", false, "do not install Echo-RS on the node now")
	acc = addAccountFlags(setup)
	cmd.AddCommand(setup)
	panelInstallCmds(g, cmd)
	cmd.AddCommand(panelPasswordCmd(g), panelLoginCmd(g), panelPluginCmd(g))
	cmd.AddCommand(&cobra.Command{
		Use: "info", Short: "Show the panel connection",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			c := a.Cfg.Panel
			return g.print(c, func(w io.Writer) {
				fmt.Fprintf(w, "Panel:  %s (%s, local %t)\nNode:   #%d\nEgg:    #%d (nest %q)\nMounts: %v\nOwner:  user #%d\nPorts:  on %s (alias %s)\nEcho-RS: %s\n",
					c.URL, c.Kind, c.Local, c.NodeID, c.EggID, c.Nest, c.MountIDs, c.OwnerID, c.BindIP, c.Alias, a.Cfg.StoreDir())
			})
		},
	})
	return cmd
}

func eggCmd(g *globals) *cobra.Command {
	cmd := &cobra.Command{Use: "egg", Short: "Export or update the Echo VR egg"}
	var format, image, out string
	export := &cobra.Command{
		Use: "export", Short: "Write the egg for importing by hand (ptdl = Pterodactyl, plcn = Pelican)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if image == "" {
				image = pcfg.DefaultImage
				if a, err := g.app(); err == nil {
					image = a.Cfg.Image
				}
			}
			b, err := egg.Render(format, egg.Spec{Image: image, Version: core.Version})
			if err != nil {
				return err
			}
			if out == "-" || out == "" {
				_, err = g.out.Write(append(b, '\n'))
				return err
			}
			return os.WriteFile(out, append(b, '\n'), 0o644)
		},
	}
	export.Flags().StringVar(&format, "format", "ptdl", "ptdl (Pterodactyl JSON) or plcn (Pelican YAML)")
	export.Flags().StringVar(&image, "image", "", "server image")
	export.Flags().StringVarP(&out, "output", "o", "-", "file to write")
	cmd.AddCommand(export)
	return cmd
}

func serverCmd(g *globals) *cobra.Command {
	cmd := &cobra.Command{Use: "server", Aliases: []string{"servers", "s"}, Short: "Echo VR servers in the panel"}
	cmd.AddCommand(&cobra.Command{
		Use: "ls", Aliases: []string{"list"}, Short: "List Echo VR servers",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			list, err := a.Servers(cmd.Context())
			if err != nil {
				return err
			}
			type row struct {
				Name, Identifier, State, Version, Registered, Error, Approve string
				Port, Matches, Restarts                                      int
			}
			var rows []row
			for _, s := range list {
				r := row{Name: s.Name(), Identifier: s.Panel.Identifier, State: s.State(), Port: s.Port}
				if st := s.Status; st != nil {
					r.Version, r.Matches, r.Restarts = st.RuntimeVersion, st.SessionsTotal, st.Restarts
					if r.State == string(status.StateFailed) || r.State == string(status.StateBackoff) {
						r.Error = st.LastError
					}
					if s.Up() {
						r.Approve = st.SignInURL
					}
					if st.PublicIP != "" {
						r.Registered = fmt.Sprintf("%s:%d", st.PublicIP, st.Port)
					}
				}
				rows = append(rows, r)
			}
			return g.print(rows, func(w io.Writer) {
				if len(rows) == 0 {
					fmt.Fprintln(w, "No Echo VR servers yet. Create some with: evr-ptero server create --count 2")
					return
				}
				var t [][]string
				for _, r := range rows {
					if r.Approve != "" {
						r.Error = "approve: " + r.Approve
					}
					t = append(t, []string{r.Name, r.Identifier, strconv.Itoa(r.Port), r.State, dash(r.Version), dash(r.Registered), strconv.Itoa(r.Matches), strconv.Itoa(r.Restarts), r.Error})
				}
				g.table("NAME\tID\tPORT\tSTATE\tECHO-RS\tREGISTERED AS\tMATCHES\tRESTARTS\tNOTE", t)
			})
		},
	})
	var count int
	var regions, guilds string
	create := &cobra.Command{
		Use: "create", Short: "Create servers on free ports of the node and start them",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			var set instance.Settings
			if cmd.Flags().Changed("regions") {
				set.Regions = splitList(regions)
			}
			if cmd.Flags().Changed("guilds") {
				set.Guilds = splitList(guilds)
			}
			_, err = a.CreateServers(cmd.Context(), count, set, func(s string) { g.say("%s", s) })
			return err
		},
	}
	create.Flags().IntVarP(&count, "count", "n", 1, "how many servers")
	create.Flags().StringVar(&regions, "regions", "", "comma-separated regions")
	create.Flags().StringVar(&guilds, "guilds", "", "comma-separated guild IDs")
	cmd.AddCommand(create)
	cmd.AddCommand(serverMatchCmd(g))
	for _, sig := range []string{"start", "stop", "restart", "kill"} {
		sig := sig
		cmd.AddCommand(&cobra.Command{
			Use: sig + " SERVER...", Short: strings.ToUpper(sig[:1]) + sig[1:] + " servers (name, ID or UUID)", Args: cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				a, err := g.app()
				if err != nil {
					return err
				}
				var errs []error
				for _, ref := range args {
					s, err := a.Find(cmd.Context(), ref)
					if err == nil {
						err = a.Power(cmd.Context(), s, sig)
					}
					if err != nil {
						errs = append(errs, fmt.Errorf("%s: %w", ref, err))
					} else {
						g.say("%s: %s sent", s.Name(), sig)
					}
				}
				return errors.Join(errs...)
			},
		})
	}
	cmd.AddCommand(&cobra.Command{
		Use: "reinstall SERVER", Short: "Run the egg's install step again", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			s, err := a.Find(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := a.Panel().Reinstall(cmd.Context(), s.Panel.ID); err != nil {
				return err
			}
			g.say("%s: reinstalling", s.Name())
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use: "rm SERVER", Short: "Delete a server from the panel", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			s, err := a.Find(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if !g.confirm("Delete " + s.Name() + " from the panel?") {
				return errors.New("cancelled (use --yes)")
			}
			return a.Delete(cmd.Context(), s)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use: "logs SERVER", Short: "Follow a server's console", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			s, err := a.Find(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.Console(cmd.Context(), s, func(l string) { fmt.Fprintln(g.out, l) })
		},
	})
	var eRegions, eGuilds, eRuntime string
	var eTick int
	var noRestart, eAllocate bool
	edit := &cobra.Command{
		Use: "edit SERVER", Short: "Change a server's settings (restarts it if running)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			s, err := a.Find(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			fl := cmd.Flags()
			return a.UpdateServer(cmd.Context(), s, func(set *instance.Settings) {
				if fl.Changed("regions") {
					set.Regions = splitList(eRegions)
				}
				if fl.Changed("guilds") {
					set.Guilds = splitList(eGuilds)
				}
				if fl.Changed("version") {
					set.Runtime = eRuntime
				}
				if fl.Changed("tick-rate") {
					set.TickRate = eTick
				}
				if fl.Changed("allocate-only") {
					set.AllocateOnly = eAllocate
				}
			}, !noRestart)
		},
	}
	edit.Flags().StringVar(&eRegions, "regions", "", "comma-separated regions")
	edit.Flags().StringVar(&eGuilds, "guilds", "", "comma-separated guild IDs")
	edit.Flags().StringVar(&eRuntime, "version", "", `Echo-RS release like v0.8.4 or "current"`)
	edit.Flags().IntVar(&eTick, "tick-rate", 0, "frames a second (10-240)")
	edit.Flags().BoolVar(&eAllocate, "allocate-only", false, "keep the server out of public matchmaking")
	edit.Flags().BoolVar(&noRestart, "no-restart", false, "apply at the next restart")
	cmd.AddCommand(edit)
	return cmd
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// addAccountFlags adds --discord-id and --password-stdin; the returned function
// reads the account (empty without the flags).
func addAccountFlags(cmd *cobra.Command) func() (auth.Account, error) {
	var id string
	var stdin bool
	cmd.Flags().StringVar(&id, "discord-id", "", "Discord ID of the EchoVRCE host account")
	cmd.Flags().BoolVar(&stdin, "password-stdin", false, "read the host account's EchoVRCE password from stdin")
	return func() (auth.Account, error) {
		if (id != "") != stdin {
			return auth.Account{}, errors.New("--discord-id and --password-stdin go together")
		}
		if !stdin {
			return auth.Account{}, nil
		}
		p, err := readSecret("EchoVRCE password: ")
		if err != nil {
			return auth.Account{}, err
		}
		acc := auth.Account{DiscordID: id, Password: p}
		return acc, acc.Validate()
	}
}

func accountCmd(g *globals) *cobra.Command {
	cmd := &cobra.Command{Use: "account", Short: "How the servers sign in to EchoVRCE",
		Long: "Each server signs in on its own: it shows a link the first time it starts and stays\nsigned in once you approved it with your EchoVRCE host account. With a stored Discord\nID and EchoVRCE password (account set) all servers use that account instead."}
	cmd.AddCommand(&cobra.Command{
		Use: "status", Aliases: []string{"ls"}, Short: "Show which servers are signed in, and the links to approve",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			acc := a.Secrets.Account()
			if acc.Password == "" {
				list, err := a.SignIns(cmd.Context())
				if err != nil {
					return err
				}
				return g.print(list, func(w io.Writer) {
					var rows [][]string
					for _, s := range list {
						rows = append(rows, []string{s.Server, s.Text()})
					}
					g.table("SERVER\tSIGN-IN", rows)
				})
			}
			res := struct {
				DiscordID string `json:"discord_id,omitempty"`
				Username  string `json:"username,omitempty"`
				SignedIn  bool   `json:"signed_in"`
				Error     string `json:"error,omitempty"`
			}{DiscordID: acc.DiscordID}
			name, err := core.CheckAccount(cmd.Context(), acc)
			if err != nil {
				res.Error = err.Error()
			} else {
				res.Username, res.SignedIn = name, true
			}
			return g.print(res, func(w io.Writer) {
				if res.SignedIn {
					fmt.Fprintf(w, "signed in as %s (Discord ID %s)\n", res.Username, res.DiscordID)
				} else {
					fmt.Fprintf(w, "%s\n", res.Error)
				}
			})
		},
	})
	var id string
	set := &cobra.Command{
		Use: "set", Short: "Sign all servers in with a Discord ID and EchoVRCE password", Args: cobra.NoArgs,
		Long:    "Checks the account with EchoVRCE, stores it (readable by root only) and puts it\ninto every Echo VR server's variables. Servers that host no match restart. The\npassword is asked for, or read from stdin when something is piped in.",
		Example: `  echo "$PASSWORD" | evr-ptero account set --discord-id 1234`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			if id == "" {
				id = a.Secrets.Account().DiscordID
			}
			if err := auth.ValidDiscordID(id); err != nil {
				return fmt.Errorf("--discord-id: %w", err)
			}
			p, err := readSecret("EchoVRCE password: ")
			if err != nil {
				return err
			}
			_, err = a.SetAccount(cmd.Context(), auth.Account{DiscordID: id, Password: p}, func(s string) { g.say("%s", s) })
			return err
		},
	}
	set.Flags().StringVar(&id, "discord-id", "", "Discord ID of the host account (default: the stored one)")
	cmd.AddCommand(set)
	cmd.AddCommand(&cobra.Command{
		Use: "forget", Short: "Remove the stored account, so each server signs in with a link", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			if !g.confirm("Remove the stored EchoVRCE account? Each server then asks for a link to be approved.") {
				return errors.New("cancelled (use --yes)")
			}
			return a.ForgetAccount(cmd.Context(), func(s string) { g.say("%s", s) })
		},
	})
	return cmd
}

func panelPasswordCmd(g *globals) *cobra.Command {
	var email string
	var stdin, generate bool
	c := &cobra.Command{
		Use:   "password",
		Short: "Change a panel user's password (default: the admin)",
		Long: `Sets a new password through the panel's API. Without --user it changes the
admin account the installer created (or the first admin). Asks for the new
password twice; --generate makes one and prints it; --password-stdin reads it.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			var pw string
			switch {
			case generate:
				pw = panelinstall.RandomPassword()
			case stdin || !term.IsTerminal(int(os.Stdin.Fd())):
				if pw, err = readSecret(""); err != nil {
					return err
				}
			default:
				if pw, err = readSecret("New panel password: "); err != nil {
					return err
				}
				again, err := readSecret("Again: ")
				if err != nil {
					return err
				}
				if again != pw {
					return errors.New("the passwords do not match")
				}
			}
			u, err := a.SetPanelPassword(cmd.Context(), email, pw)
			if err != nil {
				return err
			}
			if generate {
				g.say("New password for %s (%s): %s", u.Email, u.Username, pw)
			} else {
				g.say("Password of %s (%s) changed.", u.Email, u.Username)
			}
			return nil
		},
	}
	c.Flags().StringVar(&email, "user", "", "email of the panel user (default: the admin)")
	c.Flags().BoolVar(&stdin, "password-stdin", false, "read the new password from stdin")
	c.Flags().BoolVar(&generate, "generate", false, "generate a password and print it")
	return c
}

func panelLoginCmd(g *globals) *cobra.Command {
	var show bool
	c := &cobra.Command{
		Use:   "login",
		Short: "Show the panel admin login the installer created on this host",
		RunE: func(cmd *cobra.Command, _ []string) error {
			email, user, pw := panelinstall.AdminLogin()
			if email == "" {
				return errors.New("no panel was installed on this host by evr-ptero")
			}
			url := ""
			if a, err := g.app(); err == nil {
				url = a.Cfg.Panel.URL
			}
			if !show {
				pw = "(hidden; --show-password prints it)"
			}
			return g.print(map[string]string{"url": url, "email": email, "username": user}, func(w io.Writer) {
				fmt.Fprintf(w, "Panel:    %s\nEmail:    %s\nUsername: %s\nPassword: %s\n", url, email, user, pw)
			})
		},
	}
	c.Flags().BoolVar(&show, "show-password", false, "print the password")
	return c
}
