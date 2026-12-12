package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	maxRooms          = 500
	maxClientsPerRoom = 16
	roomIdleTTL       = 72 * time.Hour
	unusedGrace       = 10 * time.Minute   // a full room table may drop an unused room only after this (evictUnusedLocked)
	gameIdleTTL       = 7 * 24 * time.Hour // rooms with an unfinished game are kept longer
	maxOvertime       = 10 * time.Minute   // NASPA: exceeding 10 min of overtime loses the game
)

// Bot pacing (the room's "computer speed"): a computer move waits a human-feeling beat after the previous move, longer
// after a bingo (the TV celebrates), and while a screen is still announcing the previous move (see "hold" in handle),
// plus a short pause once it has finished, so the announcer is never talked over. botMaxWait caps the announcer wait
// if a screen never reports back.
type botPace struct{ Beat, Jitter, Bingo, AfterVoice time.Duration }

var (
	BotSpeeds = []string{"quick", "normal", "relaxed"} // "normal" is the default
	botPaces  = map[string]botPace{
		"quick":   {Beat: 1000 * time.Millisecond, Jitter: 500 * time.Millisecond, Bingo: 3000 * time.Millisecond, AfterVoice: 300 * time.Millisecond},
		"normal":  {Beat: 2500 * time.Millisecond, Jitter: 1000 * time.Millisecond, Bingo: 4500 * time.Millisecond, AfterVoice: 1200 * time.Millisecond},
		"relaxed": {Beat: 5000 * time.Millisecond, Jitter: 2000 * time.Millisecond, Bingo: 7000 * time.Millisecond, AfterVoice: 2500 * time.Millisecond},
	}
	botMaxWait = 20 * time.Second
	botPoll    = 150 * time.Millisecond
)

func (r *Room) paceLocked() botPace {
	if r.testPace != nil {
		return *r.testPace
	}
	if p, ok := botPaces[r.settings.BotSpeed]; ok {
		return p
	}
	return botPaces["normal"]
}

var TimeOptions = []int{0, 15, 30, 45, 60, 75, 90, 105, 120} // minutes per player for the whole game; 0 = untimed

var Themes = []string{"woogles", "woogles-dark", "balsa", "forest", "pastel", "midnight"}

type Client struct {
	role   string // "tv" | "player"
	seat   int    // -1 if not seated
	send   chan []byte
	bucket *tokenBucket
	voice  bool           // TV only: its announcer is on and can speak (reported by the TV)
	rv     *reviewSession // a player's own look back at an earlier game while a new one is on (analysis.go)
	hold   string         // "game/move" this screen is announcing (a bot waits for it), see "hold" in handle
	quiet  time.Time      // when it finished announcing hold (zero: still talking)
}

type Seat struct {
	Name  string `json:"name"`
	Token string `json:"token,omitempty"`
	Bot   bool   `json:"bot,omitempty"`
	Level string `json:"level,omitempty"` // bot strength id
	// The player's woogles.io account, if they linked one (woogles.go)
	Woogles *WooglesLink `json:"woogles,omitempty"`
}

type PreviewState struct {
	Seat  int    `json:"seat"`
	Tiles []Tile `json:"tiles"`
	Score *int   `json:"score"`
	Err   string `json:"err,omitempty"`
}

type Settings struct {
	Lexicon string `json:"lexicon"`
	TimeMin int    `json:"timeMin"`
	Theme   string `json:"theme"`
	Bot     string `json:"bot"` // computer opponent strength
	// How long the computer pauses before moving (BotSpeeds; see botPaces)
	BotSpeed string `json:"botSpeed"`
	// Background music on the TV (only offered when the server has WT_MUSIC_STREAMS; see music.go)
	Music    string `json:"music"`    // always, breaks (lobby, paused clock, game over) or off
	Station  int    `json:"station"`  // index into the server's station list
	MusicVol string `json:"musicVol"` // low, med, high
}

// Clock is a NASPA-style chess clock: each player has a total time bank for the whole game.
// Remaining is indexed by seat and may go negative (overtime).
type Clock struct {
	InitialMs int64    `json:"initialMs"`
	Remaining [2]int64 `json:"remaining"`
	Running   int      `json:"running"` // seat whose clock runs, -1 = stopped
	Paused    bool     `json:"paused"`
	since     time.Time
}

func (c *Clock) charge(now time.Time) {
	if c.Running >= 0 && !c.Paused && !c.since.IsZero() {
		c.Remaining[c.Running] -= now.Sub(c.since).Milliseconds()
	}
	c.since = now
}

func (c *Clock) live(seat int, now time.Time) int64 {
	r := c.Remaining[seat]
	if c.Running == seat && !c.Paused && !c.since.IsZero() {
		r -= now.Sub(c.since).Milliseconds()
	}
	return r
}

// overtimePenalty: 10 points per minute or fraction of a minute of overtime (NASPA rule).
func overtimePenalty(remainingMs int64) int {
	if remainingMs >= 0 {
		return 0
	}
	over := -remainingMs
	return int(10 * ((over + 59999) / 60000))
}

// Match holds one game's state on top of the Macondo engine.
type Match struct {
	eng       *Engine
	Clock     *Clock    `json:"clock,omitempty"`
	Adj       [2]int    `json:"adj"`                 // score adjustments by seat (time penalties)
	EndReason string    `json:"endReason,omitempty"` // "", "time", "resign"
	Winner    *int      `json:"winner,omitempty"`    // forced winner seat (time/resign)
	Extra     []MoveLog `json:"extra,omitempty"`     // penalty log entries (seat-indexed)
	Review    *Review   `json:"review,omitempty"`    // post-game analysis (analysis.go)
	Recorded  bool      `json:"recorded,omitempty"`  // counted in the players' Woogles-TV records (records.go)
}

type Room struct {
	Code    string
	JoinKey string
	TVKey   string
	mu      sync.Mutex
	// Tests only: this room's bot pace and longest wait, in place of botPaces and botMaxWait (so a test never
	// changes the shared ones while another test's bot is still waiting).
	testPace    *botPace
	testMaxWait time.Duration
	seats       [2]*Seat
	clients     map[*Client]bool
	m           *Match
	// order[engineIdx] = seat. Swapped on rematch so the other seat starts.
	order     [2]int
	settings  Settings
	preview   *PreviewState
	gameNo    int
	lastUsed  time.Time
	baseURL   string
	deleted   bool
	linkLimit *tokenBucket
	defLimit  *tokenBucket  // word definition lookups
	ttsLimit  *tokenBucket  // server speech (tts.go), created on first use
	games     []*pastGame   // finished games kept for their review and game file, oldest first (analysis.go)
	rv        reviewSession // the shared review walkthrough (on the TV)
	rvTimer   *time.Timer   // its idle countdown
	reviewIDs int
}

var globalJoin = newTokenBucket(5, 100) // 300/minute across everyone: code lookups + TV links

// linkTV sends room `to` (credentials included) to the TV clients currently showing room `code`.
func linkTV(code string, to *Room, from string) error {
	tvRoom := getRoom(code)
	if tvRoom == to {
		return errors.New("That TV is already showing this game")
	}
	if tvRoom == nil {
		time.Sleep(300 * time.Millisecond)
		return errors.New("No TV is showing that code")
	}
	to.mu.Lock()
	msg := map[string]any{"t": "switch", "code": to.Code, "tvKey": to.TVKey, "from": from}
	to.mu.Unlock()
	tvRoom.mu.Lock()
	defer tvRoom.mu.Unlock()
	msg["ask"] = tvRoom.playingLocked() // don't yank a TV out of a game in progress without OK
	n := 0
	for c := range tvRoom.clients {
		if c.role == "tv" {
			sendJSON(c, msg)
			n++
		}
	}
	if n == 0 {
		return errors.New("That TV isn't connected right now")
	}
	return nil
}

var (
	roomsMu  sync.Mutex
	rooms    = map[string]*Room{}
	roomsDir string
)

const codeAlphabet = "BCDFGHJKLMNPQRSTVWXZ" // no vowels -> no accidental words
const codeLen = 6

func newCode() string {
	var sb strings.Builder
	for i := 0; i < codeLen; i++ {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		sb.WriteByte(codeAlphabet[n.Int64()])
	}
	return sb.String()
}

// newSecret returns 128 bits of randomness, URL-safe.
func newSecret() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func secretEq(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

var errTooManyRooms = errors.New("server is busy, try again later")

// defaultSettings is what a new room starts with. The theme and music volume can be set per server
// (WT_THEME, WT_MUSIC_VOL; see initDefaults).
var defaultSettings = Settings{Lexicon: Lexicons[0], Theme: Themes[0], Bot: "better", BotSpeed: "normal", Music: MusicModes[0], MusicVol: "med"}

// initDefaults reads the server's own defaults for new rooms: WT_THEME (one of Themes) and WT_MUSIC_VOL (low, med, high).
func initDefaults() {
	if t := os.Getenv("WT_THEME"); t != "" {
		if slices.Contains(Themes, t) {
			defaultSettings.Theme = t
		} else {
			slog.Warn("WT_THEME is not a theme; using the standard one", "value", t, "themes", strings.Join(Themes, ", "))
		}
	}
	if v := os.Getenv("WT_MUSIC_VOL"); v != "" {
		if slices.Contains(MusicVols, v) {
			defaultSettings.MusicVol = v
		} else {
			slog.Warn("WT_MUSIC_VOL is not low, med or high; using med", "value", v)
		}
	}
}

// RoomLook is what the screen creating a room asks it to start with: the theme, music and computer speed it last
// used, so they stick from one new game to the next. Anything empty or unknown keeps the server's default.
type RoomLook struct {
	Theme    string `json:"theme"`
	Music    string `json:"music"`
	MusicVol string `json:"musicVol"`
	Station  *int   `json:"station"`
	BotSpeed string `json:"botSpeed"`
}

func (l RoomLook) apply(s *Settings) {
	if slices.Contains(Themes, l.Theme) {
		s.Theme = l.Theme
	}
	if slices.Contains(MusicModes, l.Music) {
		s.Music = l.Music
	}
	if slices.Contains(MusicVols, l.MusicVol) {
		s.MusicVol = l.MusicVol
	}
	if l.Station != nil && *l.Station >= 0 && *l.Station < len(musicStations) {
		s.Station = *l.Station
	}
	if slices.Contains(BotSpeeds, l.BotSpeed) {
		s.BotSpeed = l.BotSpeed
	}
}

func createRoom(base string, look RoomLook) (*Room, error) {
	roomsMu.Lock()
	defer roomsMu.Unlock()
	if len(rooms) >= maxRooms && !evictUnusedLocked() {
		return nil, errTooManyRooms
	}
	code := newCode()
	for rooms[code] != nil {
		code = newCode()
	}
	r := &Room{Code: code, JoinKey: newSecret(), TVKey: newSecret(), clients: map[*Client]bool{}, linkLimit: newTokenBucket(0.1, 5), defLimit: newTokenBucket(0.2, 8),
		order: [2]int{0, 1}, settings: defaultSettings, lastUsed: time.Now(), baseURL: base}
	look.apply(&r.settings)
	rooms[code] = r
	stats.RoomsCreated.Add(1)
	raisePeak(&stats.PeakRooms, int64(len(rooms)))
	r.mu.Lock()
	r.saveLocked()
	r.mu.Unlock()
	return r, nil
}

// evictUnusedLocked makes space when the room table is full (roomsMu held): it removes the room that has gone
// longest without use among those nobody ever used (no one connected, no one ever sat down, no game played) and
// that have been idle at least unusedGrace. Without it, anyone could fill the table with empty rooms (each lasts
// roomIdleTTL) and no one could start a game. It reports whether it removed one.
func evictUnusedLocked() bool {
	var oldest *Room
	var oldestUsed time.Time
	for _, r := range rooms {
		r.mu.Lock()
		unused := !r.deleted && len(r.clients) == 0 && r.m == nil && r.gameNo == 0 && len(r.games) == 0 &&
			r.seats[0] == nil && r.seats[1] == nil && time.Since(r.lastUsed) > unusedGrace
		used := r.lastUsed
		r.mu.Unlock()
		if unused && (oldest == nil || used.Before(oldestUsed)) {
			oldest, oldestUsed = r, used
		}
	}
	if oldest == nil {
		return false
	}
	oldest.mu.Lock()
	oldest.deleted = true
	if roomsDir != "" {
		os.Remove(oldest.file())
	}
	oldest.mu.Unlock()
	delete(rooms, oldest.Code)
	slog.Info("room table full: removed an unused room to make space", "idle", time.Since(oldestUsed).Round(time.Minute))
	return true
}

func getRoom(code string) *Room {
	roomsMu.Lock()
	defer roomsMu.Unlock()
	return rooms[strings.ToUpper(strings.TrimSpace(code))]
}

func (r *Room) joinURL() string {
	base := r.baseURL
	if pub := os.Getenv("PUBLIC_URL"); pub != "" {
		base = strings.TrimRight(pub, "/")
	}
	return base + "/p/" + r.Code + "#k=" + r.JoinKey
}

func reapRooms() {
	for range time.Tick(10 * time.Minute) {
		roomsMu.Lock()
		for k, r := range rooms {
			r.mu.Lock()
			idle := len(r.clients) == 0 && time.Since(r.lastUsed) > r.ttlLocked()
			if idle {
				r.deleted = true
				os.Remove(r.file())
			}
			r.mu.Unlock()
			if idle {
				delete(rooms, k)
			}
		}
		roomsMu.Unlock()
	}
}

// clockWatch enforces the NASPA 10-minutes-of-overtime limit.
func clockWatch() {
	for range time.Tick(500 * time.Millisecond) {
		roomsMu.Lock()
		list := make([]*Room, 0, len(rooms))
		for _, r := range rooms {
			list = append(list, r)
		}
		roomsMu.Unlock()
		now := time.Now()
		for _, r := range list {
			r.mu.Lock()
			if r.m != nil && !r.overLocked() && r.m.Clock != nil {
				c := r.m.Clock
				if c.Running >= 0 && c.live(c.Running, now) < -maxOvertime.Milliseconds() {
					r.timeLossLocked(c.Running)
				}
			}
			r.mu.Unlock()
		}
	}
}

// ---- persistence ----

type savedRoom struct {
	Code     string          `json:"code"`
	JoinKey  string          `json:"joinKey"`
	TVKey    string          `json:"tvKey"`
	Seats    [2]*Seat        `json:"seats"`
	Order    [2]int          `json:"order"`
	Settings Settings        `json:"settings"`
	GameNo   int             `json:"gameNo"`
	LastUsed time.Time       `json:"lastUsed"`
	BaseURL  string          `json:"baseUrl"`
	Match    *Match          `json:"match,omitempty"`
	Lexicon  string          `json:"lexicon,omitempty"` // lexicon of the current match
	History  json.RawMessage `json:"history,omitempty"`
	Games    []*savedPast    `json:"games,omitempty"` // finished games kept (analysis.go)
	Past     *savedPast      `json:"past,omitempty"`  // read only: the one finished game kept by earlier versions
}

func (r *Room) file() string { return filepath.Join(roomsDir, r.Code+".json") }

func (r *Room) saveLocked() {
	if roomsDir == "" || r.deleted {
		return
	}
	sr := savedRoom{Code: r.Code, JoinKey: r.JoinKey, TVKey: r.TVKey, Seats: r.seats, Order: r.order,
		Settings: r.settings, GameNo: r.gameNo, LastUsed: r.lastUsed, BaseURL: r.baseURL}
	if r.m != nil {
		if r.m.Clock != nil {
			r.m.Clock.charge(time.Now())
		}
		h, err := r.m.eng.HistoryJSON()
		if err != nil {
			slog.Error("save history", "room", r.Code, "err", err)
			return
		}
		sr.Match, sr.Lexicon, sr.History = r.m, r.m.eng.Lexicon, h
	}
	for _, p := range r.games {
		if h, err := p.m.eng.HistoryJSON(); err == nil {
			sr.Games = append(sr.Games, &savedPast{Match: p.m, Lexicon: p.m.eng.Lexicon, History: h, Order: p.order, Seats: p.seats, GameNo: p.gameNo, Ended: p.ended})
		}
	}
	b, err := json.Marshal(sr)
	if err != nil {
		slog.Error("save room", "room", r.Code, "err", err)
		return
	}
	tmp := r.file() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		slog.Error("save room", "room", r.Code, "err", err)
		return
	}
	os.Rename(tmp, r.file())
}

func loadRooms(dir string) error {
	roomsDir = dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	n := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var sr savedRoom
		if err := json.Unmarshal(b, &sr); err != nil || sr.Code == "" {
			slog.Warn("bad room file", "file", f, "err", err)
			continue
		}
		ttl := roomIdleTTL
		if sr.Past != nil {
			sr.Games = append(sr.Games, sr.Past)
		}
		analysed := false
		for _, p := range sr.Games {
			analysed = analysed || p != nil && p.Match != nil && p.Match.Review != nil
		}
		if sr.Match != nil && (sr.Match.EndReason == "" || sr.Match.Review != nil) || analysed {
			ttl = gameIdleTTL // may be finished; the reaper re-checks precisely
		}
		if time.Since(sr.LastUsed) > ttl {
			os.Remove(f)
			continue
		}
		r := &Room{Code: sr.Code, JoinKey: sr.JoinKey, TVKey: sr.TVKey, seats: sr.Seats, order: sr.Order,
			settings: sr.Settings, gameNo: sr.GameNo, lastUsed: sr.LastUsed, baseURL: sr.BaseURL, clients: map[*Client]bool{}, linkLimit: newTokenBucket(0.1, 5), defLimit: newTokenBucket(0.2, 8)}
		if r.settings.Bot == "" {
			r.settings.Bot = "better"
		}
		if r.settings.BotSpeed == "" { // saved before computer speed existed
			r.settings.BotSpeed = "normal"
		}
		if r.settings.Music == "" { // saved before music existed
			r.settings.Music, r.settings.MusicVol = MusicModes[0], defaultSettings.MusicVol
		}
		if sr.Match != nil && len(sr.History) > 0 {
			eng, err := RestoreEngine(sr.Lexicon, sr.History)
			if err != nil {
				slog.Warn("restore game", "room", sr.Code, "err", err)
			} else {
				r.m = sr.Match
				r.m.eng = eng
				if r.m.Clock != nil {
					r.m.Clock.since = time.Now() // downtime isn't charged to anyone
				}
			}
		}
		for _, p := range sr.Games {
			if p == nil || p.Match == nil || len(p.History) == 0 {
				continue
			}
			if eng, err := RestoreEngine(p.Lexicon, p.History); err == nil {
				p.Match.eng = eng
				ended := p.Ended
				if ended.IsZero() {
					ended = sr.LastUsed
				}
				r.games = append(r.games, &pastGame{m: p.Match, order: p.Order, seats: p.Seats, gameNo: p.GameNo, ended: ended})
			}
		}
		rooms[r.Code] = r
		r.mu.Lock()
		r.maybeBotLocked()
		r.mu.Unlock()
		n++
	}
	slog.Info("rooms restored", "count", n)
	return nil
}

// ---- websocket handling ----

type inMsg struct {
	T        string `json:"t"`
	Name     string `json:"name"`
	Seat     int    `json:"seat"`
	Tiles    []Tile `json:"tiles"`
	Letters  string `json:"letters"`
	Lexicon  string `json:"lexicon"`
	TimeMin  *int   `json:"timeMin"`
	Theme    string `json:"theme"`
	Bot      string `json:"bot"`
	Code     string `json:"code"`
	Move     *int   `json:"move"`  // define: index into the game log
	Voice    *bool  `json:"voice"` // tvprefs: the TV's announcer is on
	Music    string `json:"music"`
	Station  *int   `json:"station"`
	BotSpeed string `json:"botSpeed"`
	MusicVol string `json:"musicVol"`
	Op       string `json:"op"`      // review: open, step, still, close
	Pos      *int   `json:"pos"`     // review: the move to show (-1: the overview)
	Game     int    `json:"game"`    // review: which finished game (0: the room's latest); hold/quiet: the game number
	N        *int   `json:"n"`       // hold/quiet: the number of moves in the game's log being announced
	Woogles  string `json:"woogles"` // join, woogles: the phone's woogles.io link token (woogles.go)
}

// authorize decides the client's role. Players need the room's join key (from the QR code)
// or a seat token from an earlier join; the TV needs the TV key it received when creating the room.
func (r *Room) authorize(role, key, token string) (seat int, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if role == "tv" {
		return -1, secretEq(key, r.TVKey)
	}
	for i, s := range r.seats {
		if s != nil && !s.Bot && secretEq(token, s.Token) {
			return i, true
		}
	}
	return -1, secretEq(key, r.JoinKey)
}

func (r *Room) serve(ctx context.Context, c *websocket.Conn, role string, seat int) {
	c.SetReadLimit(16 << 10)
	cl := &Client{role: role, seat: seat, send: make(chan []byte, 64), bucket: newTokenBucket(15, 40)}
	r.mu.Lock()
	if len(r.clients) >= maxClientsPerRoom {
		r.mu.Unlock()
		c.Close(websocket.StatusTryAgainLater, "room full")
		return
	}
	r.clients[cl] = true
	r.lastUsed = time.Now()
	r.broadcastLocked()
	r.mu.Unlock()
	statsClientJoined()
	defer statsClientLeft()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ping := time.NewTicker(20 * time.Second)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-cl.send:
				wctx, wc := context.WithTimeout(ctx, 10*time.Second)
				err := c.Write(wctx, websocket.MessageText, b)
				wc()
				if err != nil {
					cancel()
					return
				}
			case <-ping.C:
				pctx, pc := context.WithTimeout(ctx, 10*time.Second)
				err := c.Ping(pctx)
				pc()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			break
		}
		if !cl.bucket.allow() {
			stats.LimitMessages.Add(1)
			continue // flood protection
		}
		var m inMsg
		if json.Unmarshal(data, &m) != nil || len(m.Tiles) > 7 || len(m.Letters) > 7 {
			continue
		}
		r.handle(cl, m)
	}
	r.mu.Lock()
	delete(r.clients, cl)
	r.broadcastLocked()
	r.mu.Unlock()
}

func sendJSON(cl *Client, v any) {
	b, _ := json.Marshal(v)
	select {
	case cl.send <- b:
	default: // slow client; drop
	}
}

func (r *Room) errTo(cl *Client, msg string) {
	sendJSON(cl, map[string]any{"t": "error", "msg": msg})
}

func (r *Room) engIdx(seat int) int {
	if r.order[0] == seat {
		return 0
	}
	return 1
}

// enginePlayer maps a seat to the engine's player index (seats and engine order differ when the second seat starts).
func (r *Room) enginePlayer(seat int) int {
	for i, s := range r.order {
		if s == seat {
			return i
		}
	}
	return -1
}

func (r *Room) seatOnTurn() int {
	if r.m == nil {
		return -1
	}
	return r.order[r.m.eng.OnTurn()]
}

func (r *Room) overLocked() bool {
	return r.m != nil && (r.m.eng.Over() || r.m.EndReason != "")
}

func (r *Room) playingLocked() bool { return r.m != nil && !r.overLocked() }

// score returns the seat's score including time penalties/adjustments.
func (r *Room) score(seat int) int {
	return r.m.eng.Score(r.engIdx(seat)) + r.m.Adj[seat]
}

func (r *Room) winnerLocked() int {
	if r.m.Winner != nil {
		return *r.m.Winner
	}
	a, b := r.score(0), r.score(1)
	switch {
	case a > b:
		return 0
	case b > a:
		return 1
	}
	return -1
}

// validName cleans a player's chosen name: no control or invisible formatting characters (zero-width spaces, bidi
// overrides and isolates, byte-order marks), at most 16 characters, and a default when nothing is left.
func validName(name string, seat int) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || (r >= 0x7f && r <= 0x9f) || (r >= 0x200b && r <= 0x200f) || (r >= 0x202a && r <= 0x202e) ||
			(r >= 0x2060 && r <= 0x206f) || r == 0xfeff || r == 0x061c || r == 0x180e || r == 0x00ad {
			return -1
		}
		return r
	}, name))
	if len([]rune(name)) > 16 {
		name = string([]rune(name)[:16])
	}
	if name == "" {
		name = []string{"Player 1", "Player 2"}[seat]
	}
	return name
}

func (r *Room) handle(cl *Client, m inMsg) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastUsed = time.Now()
	defer func() {
		if p := recover(); p != nil {
			slog.Error("panic in handler", "err", p, "msg", m.T, "room", r.Code)
			r.errTo(cl, "Something went wrong")
		}
	}()
	isPlayer := cl.role == "player"
	switch m.T {
	case "join":
		if !isPlayer || m.Seat < 0 || m.Seat > 1 {
			return
		}
		s := r.seats[m.Seat]
		if s != nil && r.seatConnected(m.Seat) {
			r.errTo(cl, "That seat is taken")
			return
		}
		if cl.seat >= 0 && cl.seat != m.Seat {
			r.errTo(cl, "You already have a seat")
			return
		}
		if s == nil {
			s = &Seat{}
			r.seats[m.Seat] = s
		}
		name, link := validName(m.Name, m.Seat), wg.link(m.Woogles)
		if r.m != nil && s.Name != "" {
			name, link = s.Name, s.Woogles // mid-game takeover keeps the seat's player
		}
		// Taking over a disconnected seat gets a fresh token (old phone is locked out).
		s.Name, s.Token, s.Bot, s.Woogles = name, newSecret(), false, link
		cl.seat = m.Seat
		sendJSON(cl, map[string]any{"t": "joined", "seat": m.Seat, "token": s.Token})
		r.broadcastLocked()
	case "woogles": // a seated player linked (or unlinked) their woogles.io account
		if cl.seat < 0 || r.seats[cl.seat] == nil || r.seats[cl.seat].Bot {
			return
		}
		r.seats[cl.seat].Woogles = wg.link(m.Woogles)
		r.broadcastLocked()
	case "addbot":
		if cl.seat < 0 || r.playingLocked() {
			return
		}
		other := 1 - cl.seat
		if r.seats[other] != nil && !r.seats[other].Bot && r.seatConnected(other) {
			r.errTo(cl, "Seat is taken by a player")
			return
		}
		lv := botLevel(r.settings.Bot)
		r.seats[other] = &Seat{Name: lv.Name, Bot: true, Level: lv.ID}
		r.broadcastLocked()
	case "removebot":
		if cl.seat < 0 || r.playingLocked() {
			return
		}
		for i, s := range r.seats {
			if s != nil && s.Bot {
				r.seats[i] = nil
			}
		}
		r.broadcastLocked()
	case "leave":
		if cl.seat >= 0 && !r.playingLocked() {
			r.seats[cl.seat] = nil
			cl.seat = -1
		}
		r.broadcastLocked()
	case "settings":
		if cl.seat < 0 && cl.role != "tv" {
			return
		}
		for _, t := range Themes {
			if t == m.Theme {
				r.settings.Theme = t
			}
		}
		if slices.Contains(BotSpeeds, m.BotSpeed) {
			r.settings.BotSpeed = m.BotSpeed // any time: a bot waiting to move picks it up
		}
		if slices.Contains(MusicModes, m.Music) {
			r.settings.Music = m.Music
		}
		if slices.Contains(MusicVols, m.MusicVol) {
			r.settings.MusicVol = m.MusicVol
		}
		if m.Station != nil && *m.Station >= 0 && *m.Station < len(musicStations) {
			r.settings.Station = *m.Station
		}
		if !r.playingLocked() && cl.seat >= 0 {
			if m.Bot != "" {
				lv := botLevel(m.Bot)
				r.settings.Bot = lv.ID
				for _, s := range r.seats {
					if s != nil && s.Bot {
						s.Name, s.Level = lv.Name, lv.ID
					}
				}
			}
			for _, l := range Lexicons {
				if l == m.Lexicon {
					r.settings.Lexicon = l
				}
			}
			if m.TimeMin != nil {
				for _, t := range TimeOptions {
					if t == *m.TimeMin {
						r.settings.TimeMin = t
					}
				}
			}
		}
		r.broadcastLocked()
	case "start":
		if cl.role == "tv" && !r.tvRematchLocked() {
			return
		}
		if cl.seat < 0 && cl.role != "tv" || r.seats[0] == nil || r.seats[1] == nil {
			r.errTo(cl, "Need two players to start")
			return
		}
		if r.playingLocked() {
			return
		}
		r.archiveLocked() // keep the finished game for its review and game file
		if r.m != nil {   // rematch: other seat starts
			r.order = [2]int{r.order[1], r.order[0]}
		}
		eng, err := NewEngine(r.settings.Lexicon, [2]string{r.seats[r.order[0]].Name, r.seats[r.order[1]].Name})
		if err != nil {
			r.errTo(cl, err.Error())
			return
		}
		r.m = &Match{eng: eng}
		if r.settings.TimeMin > 0 {
			ms := int64(r.settings.TimeMin) * 60000
			r.m.Clock = &Clock{InitialMs: ms, Remaining: [2]int64{ms, ms}, Running: r.seatOnTurn(), since: time.Now()}
		}
		r.gameNo++
		r.preview = nil
		stats.GamesStarted.Add(1)
		if r.seats[0].Bot || r.seats[1].Bot {
			stats.GamesVsBot.Add(1)
		}
		r.eventLocked(map[string]any{"t": "event", "kind": "start"})
		r.broadcastLocked()
		r.maybeBotLocked()
	case "end": // abandon current game, back to lobby
		if cl.seat < 0 || r.m == nil {
			return
		}
		if r.playingLocked() {
			stats.GamesAbandoned.Add(1)
		}
		r.archiveLocked()
		r.m = nil
		r.preview = nil
		r.broadcastLocked()
	case "resign":
		if cl.seat < 0 || !r.playingLocked() {
			return
		}
		if r.m.Clock != nil {
			r.m.Clock.charge(time.Now())
			r.m.Clock.Running = -1
		}
		w := 1 - cl.seat
		r.m.Winner, r.m.EndReason = &w, "resign"
		statsGameOver("resign")
		r.recordGameLocked()
		r.preview = nil
		r.eventLocked(map[string]any{"t": "event", "kind": "resign", "seat": cl.seat})
		r.broadcastLocked()
	case "pause", "resume":
		// Players, and the TV (its remote, on the idle screen: the people are in the room with it).
		if cl.seat < 0 && cl.role != "tv" || !r.playingLocked() || r.m.Clock == nil {
			return
		}
		r.m.Clock.charge(time.Now())
		r.m.Clock.Paused = m.T == "pause"
		r.eventLocked(map[string]any{"t": "event", "kind": m.T, "seat": cl.seat})
		r.broadcastLocked()
	case "review":
		r.reviewMsgLocked(cl, m)
	case "tvprefs":
		if cl.role == "tv" && m.Voice != nil && cl.voice != *m.Voice {
			cl.voice = *m.Voice
			r.broadcastLocked() // phones stay quiet while a TV announces (see tvVoiceLocked)
		}
	case "hold", "quiet":
		// A screen announcing the latest move (or the game's start) asks a bot on turn to wait until it's done
		// talking. Only the current position counts, and botMaxWait caps the wait, so this can't stall a game.
		if r.m == nil || m.N == nil || m.Game != r.gameNo || *m.N != len(r.m.eng.Log()) {
			return
		}
		key := holdKey(m.Game, *m.N)
		if m.T == "hold" {
			cl.hold, cl.quiet = key, time.Time{}
		} else if cl.hold == key && cl.quiet.IsZero() {
			cl.quiet = time.Now()
		}
	case "define":
		// Look up the definition of a word that has been played (never anything else, so this can't be used as a
		// general dictionary proxy). The TVs get it to announce; the asker gets it to show (and speak if no TV will).
		if r.m == nil || m.Move == nil || (cl.seat < 0 && cl.role != "player") {
			return
		}
		log := r.m.eng.Log()
		i := *m.Move
		if i < 0 || i >= len(log) || log[i].Type != "play" || len(log[i].Words) == 0 {
			return
		}
		if !r.defLimit.allow() {
			stats.LimitDefine.Add(1)
			r.errTo(cl, "Too many lookups — wait a moment")
			return
		}
		mv := log[i]
		mv.Player = r.order[mv.Player]
		lex, gameNo, by := r.m.eng.Lexicon, r.gameNo, ""
		if cl.seat >= 0 && r.seats[cl.seat] != nil {
			by = r.seats[cl.seat].Name
		}
		go r.define(cl, lex, gameNo, i, mv, by)
	case "linktv":
		// A phone asks the TV showing `code` (another room, e.g. the TV app's idle lobby) to show this game.
		// The TV gets this room's TV key; the phone learns nothing about the TV's room.
		if cl.seat < 0 {
			return
		}
		if !r.linkLimit.allow() || !globalJoin.allow() {
			stats.LimitCodeQuery.Add(1)
			r.errTo(cl, "Too many tries — wait a minute")
			return
		}
		from := r.seats[cl.seat].Name
		r.mu.Unlock()
		err := linkTV(m.Code, r, from)
		r.mu.Lock()
		if err != nil {
			r.errTo(cl, err.Error())
			return
		}
		sendJSON(cl, map[string]any{"t": "notice", "msg": "Sent to the TV — it should switch in a moment"})
	case "preview":
		// Tentative tiles are private: only the placing player's own devices see the score preview. Players may also
		// preview while waiting for their turn (scored against the current board and their own rack).
		if !r.playingLocked() || cl.seat < 0 {
			return
		}
		player := r.enginePlayer(cl.seat)
		if player < 0 {
			return
		}
		p := &PreviewState{Seat: cl.seat, Tiles: m.Tiles}
		if len(m.Tiles) > 0 {
			tiles := append([]Tile(nil), m.Tiles...)
			if sc, err := r.m.eng.Preview(player, tiles); err == nil {
				p.Score = &sc
			} else {
				p.Err = err.Error()
			}
		}
		sendJSON(cl, map[string]any{"t": "preview", "preview": p})
	case "play", "pass", "exchange":
		if !r.playingLocked() {
			return
		}
		if cl.seat < 0 || cl.seat != r.seatOnTurn() {
			r.errTo(cl, "It's not your turn")
			return
		}
		if r.m.Clock != nil && r.m.Clock.Paused {
			r.errTo(cl, "The clock is paused — resume it first")
			return
		}
		var err error
		switch m.T {
		case "play":
			err = r.m.eng.Play(append([]Tile(nil), m.Tiles...))
		case "pass":
			err = r.m.eng.Pass()
		case "exchange":
			err = r.m.eng.Exchange(strings.ToUpper(m.Letters))
		}
		if err != nil {
			r.errTo(cl, err.Error())
			if m.T == "play" {
				r.eventLocked(map[string]any{"t": "event", "kind": "rejected", "seat": cl.seat, "msg": err.Error()})
			}
			return
		}
		r.afterMoveLocked(m.T, cl.seat)
	}
}

// afterMoveLocked advances the clock, finalizes the game if it ended, and notifies everyone.
func (r *Room) afterMoveLocked(kind string, seat int) {
	r.preview = nil
	stats.Moves.Add(1)
	if kind == "bot" {
		stats.BotMoves.Add(1)
	}
	if ev := r.m.eng.tp.History().Events; len(ev) > 0 && ev[len(ev)-1].IsBingo {
		stats.Bingos.Add(1)
	}
	if r.m.eng.Over() {
		statsGameOver("")
	}
	if c := r.m.Clock; c != nil {
		c.charge(time.Now())
		if r.m.eng.Over() {
			c.Running = -1
			for s := 0; s < 2; s++ {
				if p := overtimePenalty(c.Remaining[s]); p > 0 {
					r.m.Adj[s] -= p
					r.m.Extra = append(r.m.Extra, MoveLog{Player: s, Type: "time", Score: -p})
				}
			}
		} else {
			c.Running = r.seatOnTurn()
		}
	}
	r.recordGameLocked() // a no-op unless the game just ended (after the clock's penalties, so the scores are final)
	r.eventLocked(map[string]any{"t": "event", "kind": kind, "seat": seat})
	r.broadcastLocked()
	r.maybeBotLocked()
}

// timeLossLocked ends the game because `loser` exceeded 10 minutes of overtime (NASPA rule):
// the loser loses 100 points and the game; the opponent pays any overtime of their own;
// if the opponent is still behind, their score is raised to win by one. Unplayed tiles are ignored.
func (r *Room) timeLossLocked(loser int) {
	c := r.m.Clock
	c.charge(time.Now())
	c.Running = -1
	winner := 1 - loser
	r.m.Adj[loser] -= 100
	r.m.Extra = append(r.m.Extra, MoveLog{Player: loser, Type: "time", Score: -100})
	if p := overtimePenalty(c.Remaining[winner]); p > 0 {
		r.m.Adj[winner] -= p
		r.m.Extra = append(r.m.Extra, MoveLog{Player: winner, Type: "time", Score: -p})
	}
	if d := r.score(loser) - r.score(winner); d >= 0 {
		r.m.Adj[winner] += d + 1
		r.m.Extra = append(r.m.Extra, MoveLog{Player: winner, Type: "adjust", Score: d + 1})
	}
	r.m.Winner, r.m.EndReason = &winner, "time"
	statsGameOver("time")
	r.recordGameLocked()
	r.preview = nil
	r.eventLocked(map[string]any{"t": "event", "kind": "timeout", "seat": loser})
	r.broadcastLocked()
}

// maybeBotLocked schedules a computer move if a bot is on turn.
func (r *Room) maybeBotLocked() {
	if !r.playingLocked() {
		return
	}
	seat := r.seatOnTurn()
	if s := r.seats[seat]; s == nil || !s.Bot {
		return
	}
	m, gameNo := r.m, r.gameNo
	n := len(m.eng.Log())
	pace := r.paceLocked()
	beat := pace.Beat + mrand.N(pace.Jitter)
	if ev := m.eng.tp.History().Events; len(ev) > 0 && ev[len(ev)-1].IsBingo {
		beat = pace.Bingo
	}
	maxWait := botMaxWait
	if r.testMaxWait > 0 {
		maxWait = r.testMaxWait
	}
	go func() {
		start := time.Now()
		time.Sleep(beat)
		for time.Since(start) < maxWait {
			r.mu.Lock()
			wait := r.announcingLocked(holdKey(gameNo, n))
			r.mu.Unlock()
			if !wait {
				break
			}
			time.Sleep(botPoll)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.m != m || r.gameNo != gameNo || !r.playingLocked() || r.seatOnTurn() != seat {
			return
		}
		if m.Clock != nil && m.Clock.Paused {
			go func() { time.Sleep(2 * time.Second); r.mu.Lock(); r.maybeBotLocked(); r.mu.Unlock() }()
			return
		}
		if err := m.eng.BotMove(botLevel(r.seats[seat].Level).Code); err != nil {
			slog.Error("bot move", "err", err)
			m.eng.Pass()
		}
		r.afterMoveLocked("bot", seat)
	}()
}

func holdKey(game, n int) string { return strconv.Itoa(game) + "/" + strconv.Itoa(n) }

// announcingLocked: should a bot keep waiting for a screen announcing position `key`? Yes while one is still talking
// about it, and for the pace's AfterVoice once the last one finishes.
func (r *Room) announcingLocked(key string) bool {
	after := r.paceLocked().AfterVoice
	for c := range r.clients {
		if c.hold != key {
			continue
		}
		if c.quiet.IsZero() || time.Since(c.quiet) < after {
			return true
		}
	}
	return false
}

func (r *Room) seatConnected(seat int) bool {
	if s := r.seats[seat]; s != nil && s.Bot {
		return true
	}
	for c := range r.clients {
		if c.role == "player" && c.seat == seat {
			return true
		}
	}
	return false
}

// tvRematchLocked: the TV remote may start a rematch: a game just finished and every person in it has their phone
// connected (so nobody's clock starts while they're away).
func (r *Room) tvRematchLocked() bool {
	if !r.overLocked() {
		return false
	}
	for i, s := range r.seats {
		if s == nil || !s.Bot && !r.seatConnected(i) {
			return false
		}
	}
	return true
}

func (r *Room) ttlLocked() time.Duration {
	if r.playingLocked() || r.m != nil && r.m.Review != nil {
		return gameIdleTTL
	}
	for _, p := range r.games {
		if p.m.Review != nil {
			return gameIdleTTL // analysed games are kept as long as unfinished ones
		}
	}
	return roomIdleTTL
}

// Summary is a short status for game lists (TV "Games on this TV", phone "Your games").
type Summary struct {
	Code    string        `json:"code"`
	Phase   string        `json:"phase"`
	Names   []string      `json:"names"`
	Bots    []bool        `json:"bots"`
	Scores  []int         `json:"scores"`
	Turn    int           `json:"turn"`
	Winner  *int          `json:"winner,omitempty"`
	Lexicon string        `json:"lexicon"`
	Moves   int           `json:"moves"`
	Updated int64         `json:"updated"`        // unix ms
	Past    []PastSummary `json:"past,omitempty"` // earlier finished games in this room the caller played in
}

// PastSummary is an earlier finished game in a room, for the player's "Your games → Finished".
type PastSummary struct {
	Game     int      `json:"game"`
	Names    []string `json:"names"`
	Bots     []bool   `json:"bots"`
	Scores   []int    `json:"scores"`
	Winner   int      `json:"winner"`
	Lexicon  string   `json:"lexicon"`
	Ended    int64    `json:"ended"` // unix ms
	Analysed bool     `json:"analysed"`
}

// summaryFor returns the room's summary if the caller holds the TV key, the join key or a seat token.
func (r *Room) summaryFor(tvKey, key, token string) (*Summary, int, bool) {
	seat := -1
	ok := false
	if tvKey != "" {
		_, ok = r.authorize("tv", tvKey, "")
	} else {
		seat, ok = r.authorize("player", key, token)
	}
	if !ok {
		return nil, -1, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.summaryForLocked(seat)
}

func (r *Room) summaryForLocked(seat int) (*Summary, int, bool) {
	sm := &Summary{Code: r.Code, Phase: "lobby", Names: []string{"", ""}, Bots: []bool{false, false}, Scores: []int{0, 0},
		Turn: -1, Lexicon: r.settings.Lexicon, Updated: r.lastUsed.UnixMilli()}
	for i, st := range r.seats {
		if st != nil {
			sm.Names[i], sm.Bots[i] = st.Name, st.Bot
		}
	}
	if r.m != nil {
		sm.Phase = "playing"
		sm.Lexicon = r.m.eng.Lexicon
		sm.Scores = []int{r.score(0), r.score(1)}
		sm.Moves = len(r.m.eng.Log())
		if r.overLocked() {
			sm.Phase = "over"
			w := r.winnerLocked()
			sm.Winner = &w
		} else {
			sm.Turn = r.seatOnTurn()
		}
	}
	for _, p := range r.games {
		if seat < 0 || p.seats[seat] == nil || p.seats[seat].Bot {
			continue
		}
		ps := PastSummary{Game: p.gameNo, Names: []string{"", ""}, Bots: []bool{false, false}, Lexicon: p.m.eng.Lexicon,
			Ended: p.ended.UnixMilli(), Analysed: p.m.Review != nil && p.m.Review.complete()}
		g := p.review()
		nm := g.names()
		ps.Names = nm[:]
		for i := 0; i < 2; i++ {
			ps.Bots[i] = p.seats[i] != nil && p.seats[i].Bot
			ps.Scores = append(ps.Scores, p.m.eng.Score(g.engIdx(i))+p.m.Adj[i])
		}
		ps.Winner = -1
		if p.m.Winner != nil {
			ps.Winner = *p.m.Winner
		} else if ps.Scores[0] != ps.Scores[1] {
			ps.Winner = map[bool]int{true: 0, false: 1}[ps.Scores[0] > ps.Scores[1]]
		}
		sm.Past = append(sm.Past, ps)
	}
	return sm, seat, true
}

// tvVoiceLocked: is a connected TV announcing this game? Phones then leave the announcing to it, unless they opt in.
func (r *Room) tvVoiceLocked() bool {
	for c := range r.clients {
		if c.role == "tv" && c.voice {
			return true
		}
	}
	return false
}

func (r *Room) tvCount() int {
	n := 0
	for c := range r.clients {
		if c.role == "tv" {
			n++
		}
	}
	return n
}

var botLevelViews = func() []map[string]string {
	out := []map[string]string{}
	for _, b := range BotLevels {
		out = append(out, map[string]string{"id": b.ID, "name": b.Name, "desc": b.Desc})
	}
	return out
}()

// define runs outside the room lock (it may call out to the dictionary), then delivers the result.
func (r *Room) define(cl *Client, lexicon string, gameNo, idx int, mv MoveLog, by string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	d, err := defs.Define(ctx, lexicon, mv.Words[0])
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gameNo != gameNo || !r.clients[cl] {
		return
	}
	if err != nil {
		r.errTo(cl, err.Error())
		return
	}
	ev := map[string]any{"t": "event", "kind": "define", "move": idx, "player": mv.Player, "word": d.Word, "pos": mv.Pos,
		"score": mv.Score, "senses": d.Senses, "lexicon": lexicon, "by": by}
	tvVoice := false
	for c := range r.clients {
		if c.role == "tv" {
			sendJSON(c, ev)
			tvVoice = tvVoice || c.voice
		}
	}
	reply := map[string]any{"t": "define", "tvVoice": tvVoice}
	for k, v := range ev {
		if k != "t" {
			reply[k] = v
		}
	}
	sendJSON(cl, reply)
}

func (r *Room) eventLocked(ev map[string]any) {
	for c := range r.clients {
		sendJSON(c, ev)
	}
}

type seatView struct {
	Name      string  `json:"name"`
	Taken     bool    `json:"taken"`
	Bot       bool    `json:"bot,omitempty"`
	Level     string  `json:"level,omitempty"` // bot strength id, for its face
	Connected bool    `json:"connected"`
	Score     int     `json:"score"`
	RackCount int     `json:"rackCount"`
	Rack      string  `json:"rack,omitempty"` // revealed at game end
	WG        *wgView `json:"wg,omitempty"`   // linked woogles.io account (woogles.go)
	WT        *wtView `json:"wt,omitempty"`   // their Woogles-TV record, if linked (records.go)
}

type clockView struct {
	Remaining [2]int64 `json:"remaining"`
	Running   int      `json:"running"`
	Paused    bool     `json:"paused"`
	InitialMs int64    `json:"initialMs"`
}

func (r *Room) stateFor(cl *Client) map[string]any {
	phase := "lobby"
	if r.m != nil {
		phase = "playing"
		if r.overLocked() {
			phase = "over"
		}
	}
	seats := make([]seatView, 2)
	for i := 0; i < 2; i++ {
		if s := r.seats[i]; s != nil {
			seats[i].Name, seats[i].Taken, seats[i].Bot = s.Name, true, s.Bot
			if s.Bot {
				seats[i].Level = botLevelFor(s)
			} else {
				seats[i].WG = wg.view(s.Woogles, r.lexiconLocked())
				seats[i].WT = recordView(s.Woogles, false)
			}
		}
		seats[i].Connected = r.seatConnected(i)
		if r.m != nil {
			ei := r.engIdx(i)
			seats[i].Score = r.score(i)
			seats[i].RackCount = len([]rune(r.m.eng.Rack(ei)))
			if phase == "over" {
				seats[i].Rack = r.m.eng.Rack(ei)
			}
		}
	}
	st := map[string]any{
		"t": "state", "code": r.Code, "phase": phase, "settings": r.settings,
		"lexicons": Lexicons, "timeOptions": TimeOptions, "themes": Themes, "bots": botLevelViews, "tvs": r.tvCount(), "tvVoice": r.tvVoiceLocked(),
		"seats": seats, "you": cl.seat, "role": cl.role, "gameNo": r.gameNo, "joinUrl": r.joinURL(), "analysis": analysisOn(),
	}
	if h := r.headToHeadLocked(); h != nil {
		st["h2h"] = h // seat 0's record against seat 1 (both linked)
	}
	if rv := r.reviewViewLocked(cl); rv != nil {
		st["review"] = rv
	}
	if r.m != nil {
		eng := r.m.eng
		st["lexicon"] = eng.Lexicon
		st["board"] = eng.Board()
		st["bonuses"] = eng.Bonuses()
		st["bag"] = eng.BagCount()
		st["turn"] = r.seatOnTurn()
		log := eng.Log()
		for i := range log {
			log[i].Player = r.order[log[i].Player]
		}
		st["log"] = append(log, r.m.Extra...)
		if c := r.m.Clock; c != nil {
			now := time.Now()
			st["clock"] = clockView{Remaining: [2]int64{c.live(0, now), c.live(1, now)}, Running: c.Running, Paused: c.Paused, InitialMs: c.InitialMs}
		}
		if phase == "over" {
			st["winner"] = r.winnerLocked()
			st["endReason"] = r.m.EndReason
			if cl.role == "tv" {
				st["tvRematch"] = r.tvRematchLocked()
			}
		}
		if cl.seat >= 0 {
			st["rack"] = eng.Rack(r.engIdx(cl.seat))
			st["unseen"] = eng.Unseen(r.engIdx(cl.seat))
		}
	}
	return st
}

// lexiconLocked is the word list of the game on (or the next one, in the lobby).
func (r *Room) lexiconLocked() string {
	if r.m != nil {
		return r.m.eng.Lexicon
	}
	return r.settings.Lexicon
}

func (r *Room) broadcastLocked() {
	for c := range r.clients {
		sendJSON(c, r.stateFor(c))
	}
	r.saveLocked()
}
