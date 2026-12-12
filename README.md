# Woogles-TV

**A living-room crossword board game: the board is on your TV, your tiles are on your phone.**

Woogles-TV puts a full-size, tournament-rules crossword board on any TV (an Android TV / Google TV app, Chromecast,
or just a browser) while each player holds a private rack on their phone. Play a friend on the couch, or take on
the computer. Rules, scoring, the NWL23 and CSW24 dictionaries and the computer opponents all come from
[Macondo](https://github.com/domino14/macondo), the engine behind [Woogles.io](https://woogles.io), and the look
follows Woogles.io too.

It's a single Go binary with the web app built in. Run it on a $5 VPS, in Docker, or on a Raspberry Pi in the
closet.

![The TV during a game](docs/screenshots/tv-game-v5.png)

<p align="center">
  <img src="docs/screenshots/phone-game-v3.png" width="200" alt="A phone with tiles placed and a live score">
  <img src="docs/screenshots/phone-scorecard-v3.png" width="200" alt="The phone's scorecard overlay">
  <img src="docs/screenshots/phone-lobby-v4.png" width="200" alt="Choosing the dictionary, clock and computer strength">
  <img src="docs/screenshots/phone-review-v3.png" width="200" alt="Game review on a phone">
</p>

## Features

**At the TV**
- A big, readable 15×15 board with coordinates, the last move highlighted, tiles that drop in, and score pop-ups.
- Player cards with scores, the player on turn, an optional chess clock, tiles left in the bag, and a running scorecard, plus the time of day (12 or 24 hr, or off).
- Full-screen **BINGO!** celebration with confetti and a fanfare.
- **Spoken announcer**: "Bingo! Alex plays QUIXOTIC… for 98 points", lead changes, the bag running low, clock warnings and the result, with a choice of voice, speed and spelling words out.
  Optionally in a **natural server voice** ([Pocket TTS](docs/TTS.md), 15 voices) that streams to any TV that can play sound,
  LG webOS included, with the device's own speech as a backup.
- Optional **background music**: internet radio (e.g. Radio Paradise) under the game, with now playing and album covers on the TV, fading down whenever the announcer talks. *Always*, *Breaks* only, or *Off*.
- Clock warnings: chimes at 5 and 1 minute left, a 10-second countdown, and an alarm plus penalty tones in overtime.
- Driven entirely by the TV remote (D-pad + OK): theme, volume, announcer, music, **Games on this TV** (switch between games in progress), new game, and after a game **Rematch** and **Game review**. Back closes menus and the review.
- Your tiles never appear on the TV; only submitted moves do.
- **Game review** after the game, on the big screen: each move graded by Macondo (best, or a small, medium or large mistake), the best move shown on the board in green, other options with their winning chances, and the announcer reading it out. Driven from a player's phone or the remote.
- **Idle screen** after 10 minutes with no move (adjustable): a big clock, the music's album cover, and the game at a glance with live timers. Or take a break any time: **OK OK** on the remote pauses the clock and brings it up. OK again resumes; the next move or any button returns to the game.
- Left alone, a finished game makes way for a fresh new-game screen after 20 minutes, and an idle review asks "Still reviewing?" before closing.

**On your phone** (any modern browser; installable as an app/PWA)
- Tap a square (tap again to flip → / ↓), then tap tiles to type them in, or drag tiles onto the board.
- **⌫ Back** takes back the last tile; **Recall** clears the board and returns the cursor to where you started.
- **Drag tiles along your rack to rearrange them** (the others slide aside), or **Shuffle**.
- A live score of your tentative move, visible only to you. Invalid words are rejected before they're played.
- **Double-tap a word in the scorecard to hear what it means**, read by the TV's announcer (or your phone's), with the definition shown on screen.
- **📊 Analysis & game file** after a game: step through your moves with Macondo's verdicts (on the TV too), and download, share or copy the game as a **GCG** file for Woogles.io, Macondo or Quackle. Earlier games stay listed after a rematch (the last 5 per room).
- 📋 scorecard overlay, 🔍 board zoom, unseen tiles (bag + opponent), swap, pass, blanks, pause, resign, rematch.
- Phones, tall phones, **tablets** and landscape: the layout adapts (in landscape the board sits beside a full scorecard; tall screens show the latest moves under the board).
- Sound & voice settings per phone: volume, clock warnings for your own clock (with vibration), and an optional announcer for games without a TV.
- The screen stays on during a game (no dimming or auto-lock), and sleeps normally again afterwards.
- *Your games*: every game on this phone with live status (Your turn / In progress / Finished), a filter, and removal.
- Join as a spectator: anyone with the link who isn't seated sees the board and scores, never the racks.
- **Link your woogles.io account** (optional): your avatar, flag, title and woogles.io rating for the word list in play show on the TV and the phones, and when both seats are taken the TV's lobby shows a head-to-head from woogles.io (games, win rate, average score, bingos a game, best game, and who the ratings favour). You prove the account is yours by adding a short code to your *Player bio* on woogles.io (Settings → Personal info). No password, and games here don't count on woogles.io.
- **Your Woogles-TV record** (☰ → *Your Woogles-TV record*): wins, losses and draws, average score, bingos a game, best game, and your record against each computer level, from finished games here. It's kept on your phone; link your woogles.io account and the server keeps it for you instead, so it follows you to any phone and adds your head-to-head against other linked players. The TV's lobby shows linked players' records and head-to-head next to their woogles.io stats.

**Game rules & options**
- Dictionaries: **NWL23** (NASPA Word List 2023, default) or **CSW24** (Collins Scrabble Words 2024).
- **Void challenge**: phony words are refused with no penalty, so you just try again.
- Computer opponents from the Woogles ladder: BeginnerBot, BasicBot, **BetterBot** (default), STEEBot, HastyBot, each with a robot face of its own.
- Optional per-player clock for the whole game (15 min to 2 h, in 15-minute steps) with **NASPA overtime**:
  −10 points per minute or part of a minute over, and more than 10 minutes over loses the game.
- Six themes (Woogles, Woogles Dark, Balsa, Forest, Pastel, Midnight), shared by the TV and the phones.

**Getting the board on a TV: pick any**
1. **Android TV / Google TV app** (e.g. Onn 4K, Chromecast with Google TV, Shield): a tiny WebView launcher, [android/](android/README.md).
2. **Cast from Chrome on Android** to any Chromecast device. Needs a one-time Cast app ID, see [docs/CAST.md](docs/CAST.md).
3. **Any browser** on a smart TV, a laptop plugged into the TV, or a Fire TV browser: open `/tv` full-screen.

Then either scan the TV's QR code with your phones (*TV-first*), or start a game on a phone and type the TV's code
under **Show on TV** (*phone-first*).

<p align="center">
  <img src="docs/screenshots/tv-lobby-v5.png" width="49%" alt="The TV lobby with its QR code and TV code">
  <img src="docs/screenshots/tv-bingo-v3.png" width="49%" alt="A bingo celebration on the TV">
  <img src="docs/screenshots/tv-game-midnight-v3.png" width="49%" alt="The Midnight theme">
  <img src="docs/screenshots/tv-review-v3.png" width="49%" alt="Game review on the TV: a missed bingo, with the best move in green">
  <img src="docs/screenshots/tv-idle-v5.png" width="49%" alt="The idle screen: a big clock, the album cover of the song playing, and the game at a glance">
</p>

## Quick start

```sh
git clone https://github.com/jgbrwn/woogles-tv && cd woogles-tv
go build -o woogles-tv .          # Go 1.27+
./woogles-tv                      # http://localhost:8420/  (word lists download on first start, ~15 MB)
```

Open `http://<your-computer's-IP>:8420/tv` on the TV (or a second browser window), then scan the QR code with a
phone on the same network. To look around without a second person, run `./woogles-tv -demo 14`: it seeds a game
in progress against STEEBot and prints a TV link and a phone link.

**Docker:**

```sh
docker compose up -d              # builds the image (word lists included) and serves :8420
```

Want the natural announcer voice too? See [docs/TTS.md](docs/TTS.md): it's one extra Docker service either way.

## Documentation

| | |
|---|---|
| [User guide](docs/USER-GUIDE.md) | How to play: starting games, phone controls, TV remote, clocks, bots, game review, several games per TV |
| [Deployment](docs/DEPLOY.md) | Any server: binary, systemd, Docker, reverse proxies (Caddy/nginx), TLS, configuration, upgrades, backups |
| [Home network / Raspberry Pi](docs/LOCAL-NETWORK.md) | Running it on your LAN: Pi setup, addresses, local DNS, HTTPS options and caveats |
| [Android TV app](android/README.md) | Building the launcher for your own server, signing, sideloading, remote keys |
| [Google Cast](docs/CAST.md) | Registering a Cast receiver so phones can cast the board |
| [Server voice](docs/TTS.md) | The optional natural-sounding announcer voice (Pocket TTS via audio.cpp in Docker) |
| [Architecture](docs/ARCHITECTURE.md) | How it works: rooms, credentials, WebSocket protocol, persistence, security model |
| [Development](docs/DEVELOPMENT.md) | Hacking on it: dev mode, demo games, tests, code tour, adding themes |
| [Roadmap](docs/ROADMAP.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) | Ideas, how to help, reporting vulnerabilities |

## Tech stack

- **Server:** Go (standard library `net/http`), [coder/websocket](https://github.com/coder/websocket),
  [Macondo](https://github.com/domino14/macondo) + [word-golib](https://github.com/domino14/word-golib) for rules,
  move validation, scoring and bots, [go-qrcode](https://github.com/skip2/go-qrcode). Rooms are kept in memory and
  saved as JSON files. No database, no external services at runtime.
- **Web:** plain HTML, CSS and ES modules, with no framework and no build step, embedded into the binary. Sounds are
  synthesized with Web Audio. The PWA has a service worker and a manifest. Fonts: Mulish, Fjalla One, Roboto Mono (self-hosted).
- **TV:** an Android WebView launcher (Java, no Gradle; `android/build.sh`), plus a Google Cast Web Receiver page.

## Live instance

The author's instance runs at **https://woogles-tv.exe.xyz/** (on [exe.dev](https://exe.dev)). Feel free to try it;
for regular use, please host your own. It's easy and cheap, see [docs/DEPLOY.md](docs/DEPLOY.md).

## Credits & license

Woogles-TV is free software under the **GNU Affero General Public License v3.0**, see [LICENSE](LICENSE). If you run a
modified version for others over a network, you must offer them its source. The links in the app footer to this
repository are one easy way to do that.

It builds on [Macondo](https://github.com/domino14/macondo) and [word-golib](https://github.com/domino14/word-golib)
(GPL-3.0) by César Del Solar and contributors, and its look is modelled on
[Woogles.io / liwords](https://github.com/woogles-io/liwords) (AGPL-3.0). Word lists are downloaded from the Woogles
repository at runtime and are not part of this repository. NWL23 is © NASPA and CSW24 is © HarperCollins; please respect
their terms. Woogles-TV is an independent project, not affiliated with or endorsed by Woogles.io, NASPA, Collins,
Hasbro or Mattel. "Scrabble" is a trademark of its owners. See [NOTICE](NOTICE) for details.
