# Security review

A record of the security passes over Woogles-TV: what was checked, what was found and fixed, and what is accepted
or left to do. The protections themselves are described in [ARCHITECTURE.md](ARCHITECTURE.md#security-model);
to report a problem, see [SECURITY.md](../SECURITY.md).

The rule for every pass: **the game must play exactly as before.** Each fix below changes nothing a player sees in
normal use, and each pass ends with the same end-to-end run (TV, phones, a game against the computer, joining by
code, server voice, music, resigning, the game file, rematch) on the old and new builds, compared side by side.

## Pass 1: 2026-11-28

### Checked and already sound

| Area | What we found |
|---|---|
| Access | Room codes only find a room; joining needs a 128-bit key from `crypto/rand`, compared in constant time. Keys travel in URL fragments (`#k=`), so browsers don't send them on. |
| Who may do what | Every WebSocket message is checked against the sender's role and seat (`room.go` `handle`). A spectator can't play, pause or end a game; a TV can't play. The GCG file and server voice need a seat token or the TV key, never the join key alone. |
| Client IP | Rate limits use the **last** `X-Forwarded-For` entry, the one the proxy appends, not the first one, which the client controls. |
| WebSockets | Origin-checked (no cross-site WebSocket hijacking), 16 KB per message, 15 messages a second per connection, 16 connections per room, tiles and letters capped at 7. |
| HTTP | Request bodies capped (4–8 KB), `ReadHeaderTimeout`, `MaxHeaderBytes`, strict CSP (`default-src 'self'`), `X-Frame-Options: DENY`, `nosniff`, `no-referrer`, COOP, Permissions-Policy, HSTS behind HTTPS. |
| Pages | Every piece of text from outside, whether player names, dictionary definitions or song titles from radio streams, is escaped (`esc()`) or set as text, never as HTML. |
| Outbound requests | Definitions only for words already played in the game; covers from radio metadata only from public addresses, images only (no SVG), size-capped; the speech engine on localhost. |
| Files | Room files are named by server-made codes only; nothing a client sends becomes a file path, a shell command or a template. |
| Admin | The stats listener is on `127.0.0.1` (on exe.dev, a port only people with access to the VM can open); the public `/api/stats` needs a 24+ character token and slows down wrong guesses. |
| Process | Unprivileged systemd unit and a distroless, non-root Docker image. |
| Android TV app | Pages from other sites open outside the app; the JavaScript bridge can only speak text, open the app menu and report versions; the CSP blocks foreign frames. Cleartext is allowed on purpose (home-network servers, [LOCAL-NETWORK.md](LOCAL-NETWORK.md)). |

### Found and fixed

1. **Anyone could fill the room table.** One IP may create 20 rooms an hour, and an unused room lasts 3 days, so a
   single address could fill all 500 places in about a day, after which no one could start a game. Now a full
   table makes space by removing the room that has gone longest without use among those *nobody ever used*: no
   one connected, no one ever sat down, no game played, and idle at least 10 minutes. Rooms with players, games
   or a TV showing them are never touched, and nothing changes until the table is full.
2. **Vulnerable dependencies.** `govulncheck` found six known issues in code we call: five in `golang.org/x/net`
   (HTTP/2 crashes and memory exhaustion) and one in `google.golang.org/grpc`, both pulled in by Macondo. Upgraded
   to `x/net` v0.62.0 and `grpc` v1.83.2; `govulncheck` now reports none.
3. **Unlimited open sockets per address.** One IP could open thousands of WebSockets (16 per room, across rooms it
   made). Now 64 at once per IP, far above a household or party (a TV, phones and watchers).
4. **Slow request bodies.** Headers had a timeout but bodies didn't, so a client could hold connections open by
   trickling a body in. JSON bodies now get 15 seconds. The deadline is lifted once the body is read, so streamed
   responses such as server speech are unaffected.
5. **Hidden characters in names.** Names already lost control characters, zero-width characters and bidi
   overrides. Now also C1 controls, bidi isolates, invisible operators, byte-order marks, soft hyphens and the
   Arabic letter mark. Spaces are trimmed after stripping, so a name can't come out invisible.
6. **Cover fetches to internal addresses.** The cover fetcher refused loopback, private and link-local addresses.
   Now it refuses anything that isn't public internet: shared/CGNAT space (Tailscale), benchmarking, reserved and
   documentation ranges, and the IPv6 translation prefixes that can wrap an internal IPv4 address.

New tests (`security_test.go`):
- name cleaning, the public-address check, the full room table, the per-IP socket cap, and the body deadline;
- **TestMessageSurface:** the WebSocket message types are an explicit, reviewed list. A new type fails the test
  until someone reviews who may send it.
- **TestFuzzMessages:** 4,000 random, malformed and out-of-turn messages from players, spectators and a TV,
  checking that no handler crashes and the room still reports a sane state.

### For the owner to check from outside

These can't be tested from inside the VM, because the public address doesn't loop back:
- ~~The exe.dev proxy replaces a client-sent `X-Forwarded-Host`.~~ Not needed: the author's instance sets
  `PUBLIC_URL=https://woogles-tv.exe.xyz` in its systemd unit (it always had; the pass first looked only in the
  env file), so join links, QR codes and the home page's TV address always use it whatever the headers say. WebSockets still accept any page served from the address they connect
  to; `PUBLIC_URL` only adds an allowed origin and never refuses one. Other deployments: set `PUBLIC_URL` too.
- Only port 8420 is public; `https://woogles-tv.exe.xyz:8421/stats` asks for an exe.dev login in a private window.

### Follow-up: 2026-12-04

- **Listen on localhost only.** The author's instance listened on every interface (`-addr :8420`), so the game
  was reachable on the VM's own address, around the exe.dev proxy. It now listens on `127.0.0.1:8420`, as the
  stats port and the speech engine already did. The repo's systemd unit does the same by default (`WT_ADDR`, a
  new setting). Home-network installs, where phones connect straight to the server, set `WT_ADDR=:8420`
  ([LOCAL-NETWORK.md](LOCAL-NETWORK.md)).

### Accepted, by design

- **Taking over a disconnected seat.** Anyone with the join key (the QR code) can take a seat whose phone has
  dropped, even mid-game. That's how a player whose phone died gets back in. The new phone gets a fresh token
  and the old one is locked out.
- **Code guessing.** With 500 rooms in a space of 64 million codes and 10 lookups a minute per IP (300 a minute
  across everyone), a guesser with many addresses finds a few rooms a day, which gives the same access as
  scanning the QR code. A flood of wrong guesses can use up the global budget and briefly block joining by
  typed code (QR scans aren't affected).
- **Keys in the WebSocket URL.** The WebSocket address carries the key or token in its query string, so it can
  appear in proxy logs. Browsers can't add headers to WebSockets; the keys are per room and expire with it.
- **`X-Forwarded-For` without a proxy.** If the server is exposed directly, with no proxy appending the client's
  address, a client can choose its own rate-limit key. Run behind a proxy, as the deployment guide says.
- **`connect-src ws: wss:`.** The CSP allows WebSockets to any host, for older TV browsers that don't count
  same-host `wss:` as `'self'`. Pages don't run injected script (see Pages above), so this only matters together
  with another bug.

### Backlog for the next pass

- A load test: a few hundred scripted TVs and phones, measuring memory, CPU and move-to-broadcast latency.
- A CI workflow that runs `go vet`, the tests and `govulncheck` on each push (there is no CI today).
- The cover fetcher honours `HTTPS_PROXY`. With a proxy configured, the address check sees the proxy, not the
  cover's host. Nobody sets one today.
