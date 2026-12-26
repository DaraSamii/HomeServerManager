# HomeServerManager

A web dashboard for a Linux home server.

- Install it on the server. Open it from any computer on your home network.
- Sign in with a Linux user name and password.
- Files and the terminal run as that Linux user. Each user can do only what they can do over SSH.

![Dashboard](docs/screenshots/02-dashboard.png)

## Features

- **Dashboard:** CPU, memory, battery, sensors, storage, network, top processes, history charts. History is kept in memory and resets on restart.
- **Files:** file manager for your home folder. Trash, rename, copy, move, upload, download. Previews for photos, PDFs and videos. Text editor.
- **Processes:** live table with search, tree view, signals and nice.
- **Terminal:** a shell as your user, in the browser (xterm.js 6.0.0, MIT, in `web/static/vendor`). Shift+Enter, or ↵ in the key row on a phone, adds a line break without running the command.
- **Network:** read-only page that says in plain words what the server offers and who the ufw firewall lets in (anyone, home network, VPN devices), which WireGuard devices are connected, how the server is connected, and what each firewall rule does. Who can reach a port is worked out from the ufw rules, not tested by connecting. It also shows Docker ports that bypass ufw, what changed (ports, VPN devices), days left on the HTTPS certificate, internet outages, VPN traffic per device for 14 days, devices on the home network, and what ufw blocked in the last 24 hours. The page does not show firewalld or other VPN programs.
- **Settings:** appearance and options, stored in your browser.
- **Installable:** open the dashboard on your phone or computer and choose "Install app" or "Add to Home Screen" in the browser menu. It then opens in its own window, without the address bar. It still needs a connection to the server, and a browser may refuse to install it while the server uses a self-signed certificate.

## Install

Run on the server, as a normal user with sudo rights:

```sh
curl -fsSL https://raw.githubusercontent.com/DaraSamii/HomeServerManager/main/get.sh | bash
```

Or by hand:

```sh
git clone https://github.com/DaraSamii/HomeServerManager
cd HomeServerManager
./install.sh
```

- Needs Linux with systemd.
- Installs missing packages (Go, gcc, curl, iproute, PAM headers, ffmpeg, poppler-utils) with apt or dnf. sudo asks for your password.
- Go must be 1.21 or newer. The first build downloads the Go version the project needs (internet required).
- Starts the `homeservermanager` service on port 8787 (or the next free port) and enables it at boot.
- Firewall, on the first install only (an update that keeps its port changes no firewall rule):
  - firewalld active: opens the port in firewalld.
  - ufw already on: opens the port from LAN ranges only. It does not touch your SSH rules.
  - Otherwise: installs and turns on ufw. It allows SSH first, then the port from LAN ranges only, and blocks other incoming traffic.
- At first, only you can sign in. Add users with `hsmctl users add NAME`.

At the end it prints:

```
==> Running on port 8787. Users: NAME
==> Open on a computer in the same network:
    https://192.168.1.20:8787
    https://myserver.local:8787   (if .local names work)
Sign in with your Linux user name and password.
The browser warns about the certificate. Accept it only if its SHA-256 fingerprint is:
    12:7C:48:...:0B:0C
```

The server makes its own certificate, so the browser shows a warning. Check the fingerprint, then accept.

## hsmctl

| Task | Command |
|---|---|
| Status and addresses | `hsmctl status` |
| Turn off (also at boot) | `hsmctl stop` |
| Turn on | `hsmctl start` |
| Restart (open terminals close) | `hsmctl restart` |
| Change the port | `hsmctl port 8790` |
| List users | `hsmctl users` |
| Add or remove a user | `hsmctl users add NAME`, `hsmctl users remove NAME` |
| Show settings | `hsmctl config` |
| Show the log | `hsmctl logs`, `hsmctl logs -f` |
| Update to the newest `main` on GitHub | `hsmctl update` (as your normal user; open terminals close) |
| Show version | `hsmctl version` |
| Remove | `hsmctl uninstall` (users' files stay) |
| New certificate (after an IP change) | `sudo rm /var/lib/homeservermanager/*.pem`, then `hsmctl restart` |

- hsmctl uses sudo when needed.
- Port and user changes restart the service.

## Files on the server

| What | Where |
|---|---|
| Program | `/usr/local/bin/homeservermanager`, `/usr/local/bin/hsmctl` |
| Settings (`PORT`, `USERS`, `LINKS`, `SRC`) | `/etc/homeservermanager/homeservermanager.conf` |
| PAM config | `/etc/pam.d/homeservermanager` |
| Log (rotated weekly, 8 kept) | `/var/log/homeservermanager/homeservermanager.log`, also `journalctl -u homeservermanager` |
| Certificate | `/var/lib/homeservermanager/` |
| Network history | `/var/lib/homeservermanager/network.json` |

After you edit the settings file by hand, run `hsmctl restart`.

To show buttons that open other pages, for example your router, on the dashboard and below the sign-in form, set `LINKS`:

```
LINKS=Router=http://192.168.1.1,Smart home=https://home.example:8123
```

Only `http` and `https` addresses are permitted. Write a comma in an address as `%2C`. The server ignores an incorrect entry and writes it to the log. Everyone who can open the sign-in page can read these names and addresses, so do not put a password or a token in them.

The log records sign-ins, failed sign-ins, sign-outs, requests and helper processes:

```
login: refused from 192.168.1.30: NAME: Authentication failure
login: NAME signed in from 192.168.1.30
worker for NAME started (pid 4242, uid 1001)
200 POST /api/files/mkdir user=NAME ip=192.168.1.30 1ms
```

## Troubleshooting

If the install printed the addresses, the service runs. If the browser shows nothing:

- Use `https://` and the port, e.g. `https://192.168.1.20:8787`.
- Use a computer on the same network. No guest Wi-Fi, VPN or mobile data.
- Browser error:
  - **Took too long to respond:** a firewall blocks the port. Check `sudo ufw status` or `sudo firewall-cmd --list-ports`, and any other firewall (nftables, iptables, router).
  - **Refused to connect:** wrong address or port. Run `hsmctl status`.
  - **only the local network may use this server:** you are not on a private LAN address (e.g. VPN).
  - **unknown host name:** use the IP address or the `.local` name. If the server IP changed, make a new certificate.
- Check on the server:

  ```sh
  hsmctl status
  sudo ss -tlnp 'sport = :8787'
  curl -sk https://192.168.1.20:8787/api/health
  hsmctl logs
  ```

- Check from the other computer: `curl -vk https://192.168.1.20:8787/api/health`. A timeout means a firewall or the network blocks it.

Replace `192.168.1.20:8787` with your server's address and port.

## Screenshots

Taken with a demo home folder and demo processes.

| | |
|---|---|
| ![Sign in](docs/screenshots/01-sign-in.png) Sign in | ![Files](docs/screenshots/03-files.png) Files |
| ![Photo preview](docs/screenshots/04-photo-preview.png) Photo preview | ![PDF preview](docs/screenshots/05-pdf-preview.png) PDF preview |
| ![Text editor](docs/screenshots/06-editor.png) Text editor | ![Terminal](docs/screenshots/07-terminal.png) Terminal |
| ![Processes](docs/screenshots/08-processes.png) Processes | ![Settings](docs/screenshots/09-settings.png) Settings |

## Security

- Use it only on a network you trust. Do not forward the port on your router.
- A user's password gives a shell as that user, with sudo if the user has sudo. Use strong passwords.
- The main process runs as root to check passwords (PAM) and start a helper per user. The helper runs with the user's UID and groups and serves their files and terminal.
- For the Network page, the main process also runs `ufw status`, `ss`, `wg show`, `ip route` and `systemctl show` as root, without any input from the browser. It also reads `/proc/<pid>/cgroup` to find the service behind a port, and the `Address` lines of `/etc/wireguard/*/*.conf` to name VPN devices after their profile files. Every user who can sign in sees the result: firewall rules, ports, program, service and user names, VPN device names, and VPN peer addresses. WireGuard private and preshared keys are not sent.
- To watch for changes, the main process also runs `ip neigh`, `journalctl` (kernel lines, for `UFW BLOCK`), `docker ps` and `iptables -S DOCKER-USER` as root. Every user who can sign in sees the devices on your home network (name, address, hardware address) and the addresses that ufw blocked.
- The Network page contacts other machines, also when nobody has it open:
  - Once a minute it opens a connection to `1.1.1.1:443`, or to `9.9.9.9:443` if that fails, and closes it without sending data. This shows if the internet works. Change the addresses with `-probe`, or turn the check off with `-probe ""`.
  - Every 10 minutes it sends one byte to UDP port 9 of each address on the home network (networks of up to 256 addresses), so that quiet devices show up. It asks your router for their names. There is no switch for this.
- `network.json` (readable by root only) keeps home devices for 90 days after they were last seen, VPN traffic per device for 14 days, and the newest 50 changes and 20 outages.
- Only users on the list, with UID 1000 or higher, can sign in.
- Sign-in limit: 20 failed tries per address per 15 minutes. There is no overall limit, so many devices together can try more passwords.
- Behind a reverse proxy on the same machine (for example Caddy with a real certificate), listen on `127.0.0.1` and add `-proxy -hosts <public name>`. With `-proxy`, the server takes the client address from the proxy's `X-Forwarded-For`, so the sign-in limit counts each device. Without `-proxy`, all devices share the proxy's address and one device can lock out all users.
- With `-proxy`, the server trusts every program on the same machine as it trusts the proxy. A local user can send any address and so pass the sign-in limit. Use `-proxy` only if you trust all local users. `-hosts` takes plain host names, with no port. Keep the public name's DNS record on a LAN address.
- If PAM uses faillock, wrong passwords here can lock the Linux account, also for SSH.
- HTTPS with a self-signed certificate. Check the fingerprint once.
- Terminals do not open a PAM or logind session: no `limits.conf`, no audit login UID, no `XDG_RUNTIME_DIR`. `hsmctl restart` or `stop` ends all terminal processes, including tmux. Use SSH for long jobs.
- Sessions last until you close the browser or sign out, 7 days at most. A restart signs everyone out.
- The server checks the Host header, which blocks DNS rebinding.
- Only private LAN, loopback and link-local addresses can connect. Tailscale addresses (100.64.0.0/10) are refused.
- Browsers share cookies across ports. Another HTTPS service on the same host can get the session cookie.
- Tested on Fedora 44 (Chrome, Brave) and once on Debian 13. Written with an AI assistant (Claude). No outside security review.

## Development

The UI is plain HTML/CSS/JS in `web/static`, embedded in the binary. Rebuild after each change.

```sh
make test   # go vet, go test, JS tests (needs node)
make run    # serves http://127.0.0.1:18787 as you
```

On Debian/Ubuntu, run `bin/homeservermanager serve -pam-service common-auth`. Design notes: [`PLAN.md`](PLAN.md).

## License

GPL-3.0, see [`LICENSE`](LICENSE).
