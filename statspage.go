package main

// The stats page on the admin listener (WT_ADMIN_ADDR, see stats.go): GET /stats is a web page (web/stats.html)
// for a browser and JSON for anything else (or with ?format=json). Unlike the counts-only report on the public
// /api/stats, the admin report also lists every room: who is in it, the score, the clock and the last move, so the
// listener must stay private (a local address; on exe.dev, a port other than the shared one, which only people
// with access to the VM can open). Room join keys and seat tokens are never included.
//
// It also keeps a week of activity history, one sample every 5 minutes, in DATA/rooms/stats/history.json.

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type statsSeat struct {
	Name      string `json:"name"`
	Bot       bool   `json:"bot,omitempty"`
	Level     string `json:"level,omitempty"` // a bot's strength, by name
	Connected bool   `json:"connected"`       // a phone in this seat is connected (bots: always)
	Score     int    `json:"score"`
	ClockMs   *int64 `json:"clockMs,omitempty"`
	Tiles     int    `json:"tiles"`            // on the rack
	Linked    bool   `json:"linked,omitempty"` // linked to a woogles.io account (which one isn't shown)
}

type statsMove struct {
	Seat  int      `json:"seat"`
	Type  string   `json:"type"`
	Words []string `json:"words,omitempty"`
	Score int      `json:"score"`
	Bingo bool     `json:"bingo,omitempty"`
}

type statsRoom struct {
	Code       string        `json:"code"`
	Phase      string        `json:"phase"` // lobby, playing, paused, over
	GameNo     int           `json:"gameNo"`
	Lexicon    string        `json:"lexicon"`
	TimeMin    int           `json:"timeMin"`
	Seats      [2]*statsSeat `json:"seats"` // null: empty seat
	Turn       int           `json:"turn"`  // seat on turn, -1 if none
	Bag        int           `json:"bag"`
	Moves      int           `json:"moves"`
	Last       *statsMove    `json:"lastMove,omitempty"`
	Winner     *int          `json:"winner,omitempty"` // seat; absent for a tie or no game
	EndReason  string        `json:"endReason,omitempty"`
	Reviewing  bool          `json:"reviewing,omitempty"`
	TVs        int           `json:"tvs"`
	Players    int           `json:"players"` // phones in a seat, connected
	Spectators int           `json:"spectators"`
	Theme      string        `json:"theme"`
	Music      string        `json:"music,omitempty"` // station name, when music is on
	IdleSec    int64         `json:"idleSec"`         // since anything happened in the room
}

func statsRooms() []statsRoom {
	roomsMu.Lock()
	list := make([]*Room, 0, len(rooms))
	for _, r := range rooms {
		list = append(list, r)
	}
	roomsMu.Unlock()
	levelName := map[string]string{}
	for _, b := range BotLevels {
		levelName[b.ID] = b.Name
	}
	now := time.Now()
	out := make([]statsRoom, 0, len(list))
	for _, r := range list {
		r.mu.Lock()
		if r.deleted {
			r.mu.Unlock()
			continue
		}
		v := statsRoom{Code: r.Code, Phase: "lobby", GameNo: r.gameNo, Lexicon: r.settings.Lexicon, TimeMin: r.settings.TimeMin,
			Turn: -1, Theme: r.settings.Theme, IdleSec: int64(now.Sub(r.lastUsed).Seconds()), Reviewing: r.rv.open}
		if r.settings.Music != "off" && r.settings.Station < len(musicStations) {
			v.Music = musicStations[r.settings.Station].Name
		}
		for c := range r.clients {
			switch {
			case c.role == "tv":
				v.TVs++
			case c.seat >= 0:
				v.Players++
			default:
				v.Spectators++
			}
		}
		for i, s := range r.seats {
			if s == nil {
				continue
			}
			ss := &statsSeat{Name: s.Name, Bot: s.Bot, Connected: s.Bot || r.seatConnected(i), Linked: !s.Bot && s.Woogles != nil}
			if s.Bot {
				ss.Level = levelName[botLevelFor(s)]
			}
			if r.m != nil {
				ss.Score = r.score(i)
				ss.Tiles = len([]rune(r.m.eng.Rack(r.engIdx(i))))
				if c := r.m.Clock; c != nil {
					ms := c.live(i, now)
					ss.ClockMs = &ms
				}
			}
			v.Seats[i] = ss
		}
		if r.m != nil {
			eng := r.m.eng
			v.Lexicon = eng.Lexicon
			v.Bag = eng.BagCount()
			log := eng.Log()
			for _, mv := range log {
				if mv.Type == "play" || mv.Type == "exchange" || mv.Type == "pass" {
					v.Moves++
				}
			}
			for i := len(log) - 1; i >= 0; i-- {
				if mv := log[i]; mv.Type == "play" || mv.Type == "exchange" || mv.Type == "pass" {
					v.Last = &statsMove{Seat: r.order[mv.Player], Type: mv.Type, Words: mv.Words, Score: mv.Score, Bingo: mv.Bingo}
					break
				}
			}
			switch {
			case r.overLocked():
				v.Phase = "over"
				v.EndReason = r.m.EndReason
				if w := r.winnerLocked(); w >= 0 {
					v.Winner = &w
				}
			case r.m.Clock != nil && r.m.Clock.Paused:
				v.Phase, v.Turn = "paused", r.seatOnTurn()
			default:
				v.Phase, v.Turn = "playing", r.seatOnTurn()
			}
		}
		r.mu.Unlock()
		out = append(out, v)
	}
	// Games in progress first, then rooms with someone connected, then the most recently used.
	rank := func(v statsRoom) int {
		switch {
		case (v.Phase == "playing" || v.Phase == "paused") && v.TVs+v.Players > 0:
			return 0
		case v.TVs+v.Players+v.Spectators > 0:
			return 1
		}
		return 2
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := rank(out[i]), rank(out[j]); a != b {
			return a < b
		}
		return out[i].IdleSec < out[j].IdleSec
	})
	return out
}

// ---- history ----

const (
	historyEvery = 5 * time.Minute
	historyKeep  = 7 * 24 * time.Hour
)

type statsPoint struct {
	T       int64 `json:"t"` // Unix seconds
	Games   int   `json:"games"`
	Players int   `json:"players"`
	TVs     int   `json:"tvs"`
	Clients int   `json:"clients"`
}

var statsHist struct {
	mu   sync.Mutex
	path string
	pts  []statsPoint
}

// loadHistory reads the activity history from dir (if any) and adds a sample every historyEvery.
func loadHistory(dir string) {
	statsHist.mu.Lock()
	statsHist.path = filepath.Join(dir, "history.json")
	if b, err := os.ReadFile(statsHist.path); err == nil {
		if err := json.Unmarshal(b, &statsHist.pts); err != nil {
			slog.Warn("stats: history unreadable, starting over", "err", err)
			statsHist.pts = nil
		}
	}
	statsHist.mu.Unlock()
	go func() {
		for range time.Tick(historyEvery) {
			sampleHistory(time.Now())
		}
	}()
}

func sampleHistory(now time.Time) {
	n := statsNowCounts()
	p := statsPoint{T: now.Unix(), Games: n.Playing, Players: n.Players, TVs: n.TVs, Clients: n.Clients}
	statsHist.mu.Lock()
	defer statsHist.mu.Unlock()
	cut := now.Add(-historyKeep).Unix()
	i := 0
	for i < len(statsHist.pts) && statsHist.pts[i].T < cut {
		i++
	}
	statsHist.pts = append(statsHist.pts[i:], p)
	if statsHist.path == "" {
		return
	}
	b, _ := json.Marshal(statsHist.pts)
	tmp := statsHist.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		err = os.Rename(tmp, statsHist.path)
		if err != nil {
			slog.Warn("stats: history save", "err", err)
		}
	}
}

func statsHistory() []statsPoint {
	statsHist.mu.Lock()
	defer statsHist.mu.Unlock()
	return append([]statsPoint{}, statsHist.pts...)
}

// ---- the admin page ----

// adminReport is statsReport plus the rooms and the history (admin listener only).
func adminReport() map[string]any {
	rep := statsReport()
	rep["rooms"] = statsRooms()
	rep["history"] = map[string]any{"everySec": int(historyEvery.Seconds()), "points": statsHistory()}
	rep["generated"] = time.Now().UTC().Format(time.RFC3339)
	rep["defaultTheme"] = defaultSettings.Theme
	return rep
}

// wantsJSON: ?format=json or ?json, or a client that doesn't ask for HTML (curl, scripts).
func wantsJSON(r *http.Request) bool {
	q := r.URL.Query()
	if q.Get("format") == "json" || q.Has("json") {
		return true
	}
	if q.Get("format") == "html" {
		return false
	}
	return !strings.Contains(r.Header.Get("Accept"), "text/html")
}

const adminCSP = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func adminHandler(web fs.FS) http.Handler {
	mux := http.NewServeMux()
	static := http.FileServer(http.FS(web))
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if wantsJSON(r) {
			w.Header().Set("Content-Type", "application/json")
			enc := json.NewEncoder(w)
			enc.SetIndent("", "  ")
			enc.Encode(adminReport())
			return
		}
		b, err := fs.ReadFile(web, "stats.html")
		if err != nil {
			http.Error(w, "stats page missing", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	mux.Handle("GET /static/", static)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/stats", http.StatusFound) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", adminCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		h.Set("X-Frame-Options", "DENY")
		mux.ServeHTTP(w, r)
	})
}
