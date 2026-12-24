# Echo VR Server on Pterodactyl and Pelican

Run Echo VR dedicated servers with [Echo-RS](https://github.com/echo-vrce/Echo-RS) on
[Pterodactyl](https://pterodactyl.io) or [Pelican](https://pelican.dev). `evr-ptero` sets everything up: it can install
the panel and Wings for you, or prepare a panel you already run, or just give you the egg. After that it manages the
servers from a dashboard in the terminal or with plain commands. You can also manage the servers in the panel.
Echo-RS is a server of its own: it needs neither Echo VR's game files nor Wine, and runs on x86-64 and ARM64.

![The evr-ptero dashboard with three servers](docs/images/ptero-dashboard.svg)

> No panel wanted? See [Echo-VR-Server-on-Docker](https://github.com/marshmallow-mia/Echo-VR-Server-on-Docker).
> It uses the same image and the same supervisor.
>
> Running 2.x with nEVR? Read [Coming from 2.x](#coming-from-2x-nevr) first.

## Quick start

On a Debian 12 or 13 host (a VM, or a Proxmox LXC with `nesting=1,keyctl=1`):

```sh
curl -fsSL https://raw.githubusercontent.com/marshmallow-mia/pterodactyl_Echo_Server/main/install.sh | sudo sh
```

The installer downloads a checksum-verified `evr-ptero` binary of the newest release to `/usr/local/bin` (a
pre-release while there is no stable one; `EVR_VERSION=v3.0.0` picks one) and opens the setup wizard. Choose one of:

- **Install a panel with Wings on this host.** Pick Pterodactyl 1.15 (stable), Pterodactyl 2.0 (beta) or Pelican 1.0
  (release candidate), then answer a few questions: the domain, your admin email and password (or leave it empty to have one generated),
  how HTTPS is handled, and the ports.
  For HTTPS you can choose:
  - a Let's Encrypt certificate (port 80 must reach this host);
  - a reverse proxy that already handles HTTPS, such as Pangolin or Traefik;
  - a certificate you already have;
  - none, for testing.
- **Use an existing panel.** On the panel host itself, the API keys are created for you. For a panel elsewhere, paste
  an application API key, plus an admin account key so `evr-ptero` can start servers and show their console.
- **Only write the egg files** to import by hand (see [Doing it yourself](#doing-it-yourself)).

![The wizard installing a panel](docs/images/ptero-install.svg)

**Each server shows a link the first time it starts**, on its console, in the dashboard and in `evr-ptero account status`: open
it, sign in with your EchoVRCE host account and approve the server. It stays signed in. A link runs out after five minutes and
a new one follows.

You can use your Discord ID and **EchoVRCE password** (the one of your EchoVRCE account, not Discord's) for all servers instead:
in the wizard, with `c`, then `p` in the dashboard, or with `evr-ptero account set`. They are kept in
`/etc/evr-ptero/secrets.env`, which only root can read, and in the servers' variables, which only panel admins can see. Without
a password the sign-in is in the server's own files (`account.json`), which whoever may open its files in the panel can read:
use a password if you give servers to others.

`evr-ptero` then installs everything the panel needs for Echo VR:

- Echo-RS, once per node;
- the egg;
- a read-only mount;
- the game port allocations.

At the end the dashboard opens: press `a` to add servers. Run `sudo evr-ptero` again at any time to open it.

### Behind a reverse proxy (Pangolin, Traefik, …)

Choose "Behind a reverse proxy" in the wizard. You need two proxy resources, both forwarding plain http to this host:

| Hostname | Target | Proxy login |
|---|---|---|
| panel domain, e.g. `panel.example.org` | `http://<host>:80` | allowed |
| Wings domain, e.g. `wings.example.org` | `http://<host>:443` | **off**: the browser opens the console and file manager directly |

### Behind NAT

Enter the internal ports in the wizard. The game ports (UDP, from 6792) must be forwarded 1:1, with the same number
outside and inside. The backend registers a server at the address it connects from and the port the game bound, so a
forward to a different port number points players at the wrong place.

## How it works

```
/srv/echovr/echo-rs/            on the node, shared by all servers
  v0.8.4/                       an Echo-RS release, checksum-verified
  current → v0.8.4              switched by updates; servers follow once nobody plays on them
/etc/evr-ptero/config.yaml      panel connection and server defaults
/etc/evr-ptero/secrets.env      API keys (mode 0600)
```

- **The egg** runs the image `ghcr.io/marshmallow-mia/echovr-pterodactyl`. The image is
  [the Docker product's](https://github.com/marshmallow-mia/Echo-VR-Server-on-Docker) image plus the Wings entrypoint.
  The egg's variables are the server's settings: an EchoVRCE password sign-in, regions, guilds, tick rate, Echo-RS version, and whether it stays out of
  public matchmaking.
- **A read-only mount** gives every server the Echo-RS versions of the node (`/opt/echovr/echo-rs`), so an update is
  downloaded once. `evr-ptero` also adds the path to Wings' `allowed_mounts`. A server without the mount runs the version
  in its image.
- **`evr-supervisor`** runs inside each server:
  - It starts Echo-RS on the server's port with its settings, and starts it again if it ends.
  - It signs the server in: it shows a link to approve, or uses the password and says on the console when EchoVRCE refuses it.
  - It switches to a new version once nobody plays on the server.
  - A stop in the panel ends Echo-RS cleanly.
  - It writes `status.json`, `match.json` and `match-history.json`, which the dashboard and the panel plugin read.
  - It prints `[evr] READY` once the server is registered, which the panel shows as Running.

## Dashboard

`sudo evr-ptero` shows every Echo VR server of the panel with its state, the address it registered as, its Echo-RS
version, and how many matches and restarts it has had.

| Key | Action |
|---|---|
| `enter` | live console from the panel (`f` follow, `a` show all lines, `/` filter) |
| `s` / `x` / `r` / `K` | start / stop / restart / kill |
| `a` / `e` / `d` | add servers / edit one (regions, guilds, tick rate, Echo-RS version, matchmaking) / delete |
| `i` | reinstall a server (runs the egg's install step again) |
| `U` | updates of evr-ptero, Echo-RS, the panel and Wings: install, pick a version, settings |
| `M` | move servers from an old Echo egg: replace them or keep the panel servers, old logs, deleting the old files (only when the dashboard reports some) |
| `c` | the EchoVRCE sign-ins and the links to approve; `p` uses a password for all servers |
| `m` | more: updates, Echo-RS versions, Discord alerts and the background service, moving servers from an old Echo egg, the panel connection, the panel admin login (show it, set or generate a new password), re-running the setup, the egg files, uninstalling the panel |

![The m menu](docs/images/ptero-more.svg)

## Commands

Everything in the dashboard is also a command, and every command is also in the dashboard. Add `--json` for scripts and
`-y` to skip confirmations.

```
evr-ptero init                          guided setup; with flags unattended (init --help)
evr-ptero panel install|setup|info      install a panel here / prepare a panel / show the connection
evr-ptero panel login [--show-password]  the admin login the installer created
evr-ptero panel password [--user EMAIL] [--generate | --password-stdin]   change a panel user's password
evr-ptero panel uninstall [--purge-packages --purge-docker]
evr-ptero server ls
evr-ptero server create -n 2 [--regions euw] [--guilds ID,…]
evr-ptero server edit NAME --tick-rate 90 --regions euw,default
evr-ptero server start|stop|restart|kill NAME…
evr-ptero server logs NAME               follow the console
evr-ptero server reinstall|rm NAME
evr-ptero server match NAME              the current or last match
evr-ptero panel plugin install|remove|status   the panel's match plugin (Pelican)
evr-ptero account status             which servers are signed in, and the links to approve
evr-ptero account set --discord-id ID    use a password for all servers (asks for it, or reads it from stdin)
evr-ptero account forget             remove the password; servers use links again
evr-ptero runtime ls|use TAG|rollback|remove TAG|unmark TAG
evr-ptero runtime use TAG               keep the servers on a version (also: rollback)
evr-ptero runtime channel stable|beta|pinned TAG   the Echo-RS channel the servers follow
evr-ptero update [check|ls|apply|settings]   evr-ptero itself, Echo-RS, panel, Wings
evr-ptero agent install|uninstall|run|webhook URL  metrics, Discord alerts, automatic updates
evr-ptero egg export --format ptdl|plcn  the egg for importing by hand
evr-ptero migrate detect|run             move servers from the old Echo egg
```

Unattended install, for example Pelican behind a reverse proxy:

```sh
sudo evr-ptero init --mode install --product pelican --fqdn panel.example.org --wings-fqdn wings.example.org \
    --tls proxy --email you@example.org --ports 10
```

## Match stats in the panel

On Pelican, setup installs the plugin **echovr-match** (`evr-ptero panel plugin install|remove|status`). It reads what each
server's supervisor writes into its volume through Wings, so the panel needs no access to the node's disk:

- a match widget above the console: mode, map, score, clock and players;
- a **Match** page per server: both teams with their pings, events, the server's health and finished matches;
- an admin overview of every Echo VR server's match.

Echo-RS reports less than nEVR did: there are no player stats, no play-by-play and no live map for now. The plugin's
`config/echovr-match.php` sets the refresh times (`poll`).

## Updates

![The updates screen](docs/images/ptero-updates.svg)

`U` in the dashboard lists every part with the installed and the available version. `enter` updates one (you can pick
the version), `c` checks again, `s` sets how each part is updated:

| Part | What an update does | Default |
|---|---|---|
| `evr-ptero` | downloads the new release, checks it against `checksums.txt`, replaces the binary (the old one stays as `evr-ptero.prev`) and restarts; the egg and the servers move to the image released with it, each server at its next restart | notify |
| Echo-RS | installs the newest release of the channel, checks it against its checksum and tries it on one idle server first; only if that server registers do the others switch, once nobody plays on them. A version that fails is skipped (`evr-ptero runtime unmark TAG` allows it again) | auto |
| panel | backs up the panel files and database to `/var/backups/evr-ptero` (the last 3 are kept), maintenance mode, the new release, `composer install`, migrations, queue restart. If the panel API does not answer afterwards, the backup is restored | notify |
| Wings | replaces the binary and restarts Wings; game servers keep running. If Wings does not come back, the old binary is put back | notify |

The panel and Wings appear when they run on this host. Each part is `off`, `notify` (checked; shown in the dashboard
and sent as a Discord alert) or `auto` (installed by the background service), optionally only inside a time window such
as `04:00-06:00`. The panel follows its installed channel (Pterodactyl 1.x stable, or 2.x beta); you can pick any newer
release by hand, and moving to another channel, e.g. 1.x to 2.x, asks you to type the version first, because that
migration only goes forward. The same with commands:

```
evr-ptero update                                   check everything
evr-ptero update ls self|runtime|panel|wings  versions to choose from
evr-ptero update apply panel [--version V] [--dry-run]
evr-ptero update settings --panel notify --wings auto --window 04:00-06:00 [--panel-channel beta]
evr-ptero update settings --runtime-channel beta
```

### Echo-RS versions

The servers follow a channel: `stable` (full releases, the default) or `beta` (pre-releases too).
`evr-ptero runtime channel beta` switches it. To stay on one version, older or newer, pick it: `evr-ptero runtime use
v0.8.4`, Enter on the versions screen, or `c` → one version there. It stays until you pick a channel again. A rollback
stays on the version it goes back to as well.

## Alerts and metrics

A small background service on the node (dashboard: `m` → Discord alerts and the background service, or
`sudo evr-ptero agent install`) runs the update checks above, and:

- **Discord alerts.** Enter a webhook URL in the same dashboard form (or `evr-ptero agent webhook https://discord.com/api/webhooks/…`)
  and a test message is sent. You then get
  alerts when a server stops on an error, keeps restarting, stays down or recovers, and when an update is available,
  installed or fails.
- **Prometheus metrics** on `127.0.0.1:9470/metrics`.

## Doing it yourself

`evr-ptero` is not needed at run time; the egg and the image work on their own.

1. Import the egg from the [release](https://github.com/marshmallow-mia/pterodactyl_Echo_Server/releases) matching your
   panel: `egg-echovr.json` for Pterodactyl (Admin → Nests → Import Egg) or `egg-echovr.yaml` for Pelican
   (Eggs → Import).
2. Create a server with one allocation in the game port range and fill in the egg variables. Echo-RS is in the image, so
   there is nothing to download or mount.
3. Start it and open the link on its console to approve it with your EchoVRCE host account (or give it the Discord ID and
   EchoVRCE password first). It then says `signed in as …` and `[evr] READY`. The console command `sign-out` asks again.

## Coming from 2.x (nEVR)

3.0 replaces nEVR with Echo-RS. Update `evr-ptero` with `U` → evr-ptero: it then runs the panel setup itself, which updates
the egg and the servers. If you update with the installer instead, run `sudo evr-ptero panel setup` afterwards. Each server
changes over at its next restart.

- **Kept:** the servers, their ports, regions and guilds. The tick rate too, up to 240.
- **Sign-in:** if 2.x used your Discord ID and EchoVRCE password, there is nothing to do. Servers that signed in with a link
  try the sign-in they have; if EchoVRCE no longer takes it, they show a new link to approve (`c` in the dashboard, or
  `sudo evr-ptero account status`).
- **Versions:** channels, pins and versions were nEVR's, so every server starts on Echo-RS's `stable` channel.
- **Gone for now:** the live map, player stats and play-by-play on the panel's Match page.
- **Left alone:** the game files (`/srv/echovr/game`), nEVR (`/srv/echovr/nevr`), and the `.wine` and `echovr` folders in the
  servers' volumes. Nothing uses them any more; delete them when you like.

**Without evr-ptero**, importing the new egg over the old one makes the panel drop the values of the old variables. Write
down each server's regions, guilds and account first, import `egg-echovr.json` or `.yaml` over the old egg, set each server's image
to the new one, and fill them in again.

## Moving from v1

The old guide and egg are kept on the [`v1`](https://github.com/marshmallow-mia/pterodactyl_Echo_Server/tree/v1) branch.
The panel and Wings stay; the old servers are moved to the Echo-RS egg.

On the panel host, run `sudo evr-ptero` and pick "Use an existing panel". When the dashboard finds servers on an old
Echo egg, it says so; press `M` (or `m` → Move servers from an old Echo egg) and pick the servers. The form explains
both ways of moving them:

- **Replace them with new servers** (recommended): each old server is deleted and a new one is created on the same
  port, with the same name and owner, like a fresh install. It gets a new ID in the panel; subusers, schedules, backups
  and databases of the old server are gone.
- **Keep the panel servers**: each keeps its ID, subusers, schedules and backups; its egg, image, variables and mount
  are switched and the egg's install step runs again.

The old logs (`/opt/ready-at-dawn-echo-arena/logs/`) are moved to `/srv/echovr/logs/v1/`; you can also keep them where
they are or delete them. The form then asks whether to delete the old checkout (`/opt/pterodactyl_Echo_Server`), the
old game folder and the old egg with its mounts. Nothing is deleted unless you pick it and confirm. The cron jobs of
the v1 guide (`move_logs.sh`, the log cleanup) are removed together with the folder they point into.

The moved servers sign in like new ones: each shows a link to approve, unless a password is stored.

```sh
sudo evr-ptero init                                # connect to the panel
sudo evr-ptero migrate detect                      # the old servers and files
sudo evr-ptero migrate run --mode recreate         # or --mode keep; asks what to delete
sudo evr-ptero migrate run --mode recreate --logs move --remove scripts,game,panel --yes
```

Without `--remove`, `migrate run` asks for each part; `--yes` alone deletes nothing.

## Troubleshooting

- A server that stays at "starting" in the dashboard shows the reason in its console. Common ones:
  - `registration_failed`: EchoVRCE did not take the server in time. Check the 1:1 port forward and the regions and guilds.
  - `invalid_config`: a setting of the server is wrong; the message names it.
  - `sign_in`: EchoVRCE can't be asked for a link right now, or does not accept the Discord ID and password. Set them with
    `c` in the dashboard or `evr-ptero account set`.
- A server **to approve** waits for you to open its link (`c` in the dashboard, or its console).
- Under Proxmox LXC, Docker needs `nesting=1,keyctl=1`.
- Can't log in to the panel? `m` → Panel admin login and password (or `sudo evr-ptero panel login --show-password`)
  shows the admin login; set a new password there or with `evr-ptero panel password`. "Forgot password" in the panel
  needs mail, which the installer does not set up.
- The panel installer resumes where it stopped: run the same command (or the wizard) again after fixing the cause.

## Building

```sh
go test ./...
go build ./cmd/evr-ptero
docker build -f image/Dockerfile -t echovr-pterodactyl:dev .
```

The shared packages (Echo-RS releases, the account, the supervisor, status, metrics, alerts, updates) come from the Docker
repo's `pkg/`.

## License

GNU General Public License v3.0. Echo VR is property of Meta / Ready At Dawn and is not included. Echo-RS is MIT-licensed by
[echo-vrce](https://github.com/echo-vrce/Echo-RS).
