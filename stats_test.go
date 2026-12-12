package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func resetStats(t *testing.T) {
	t.Helper()
	eachCounter(&stats.counters, func(_ string, v *atomic.Int64) { v.Store(0) })
	stats.path, stats.atStart, stats.lastSave = "", nil, nil
	t.Cleanup(func() { stats.path = "" })
}

func TestStatsPersist(t *testing.T) {
	resetStats(t)
	dir := t.TempDir()
	loadStats(dir)
	since := stats.since
	stats.GamesStarted.Add(3)
	stats.Bingos.Add(1)
	saveStats()

	// A new process picks up where the last one stopped, and keeps the original start date.
	eachCounter(&stats.counters, func(_ string, v *atomic.Int64) { v.Store(0) })
	stats.since = "x"
	loadStats(dir)
	if stats.GamesStarted.Load() != 3 || stats.Bingos.Load() != 1 || stats.since != since {
		t.Fatalf("after reload: started %d bingos %d since %q (want %q)", stats.GamesStarted.Load(), stats.Bingos.Load(), stats.since, since)
	}
	stats.GamesStarted.Add(2)
	rep := statsReport()
	if got := rep["sinceRestart"].(map[string]int64)["gamesStarted"]; got != 2 {
		t.Errorf("sinceRestart gamesStarted = %d, want 2", got)
	}
	if got := rep["lifetime"].(map[string]any)["counters"].(map[string]int64)["gamesStarted"]; got != 5 {
		t.Errorf("lifetime gamesStarted = %d, want 5", got)
	}

	// A damaged file doesn't stop the server.
	os.WriteFile(filepath.Join(dir, "stats", "counters.json"), []byte("{oops"), 0o600)
	loadStats(dir)
}

func TestStatsReportCounts(t *testing.T) {
	resetStats(t)
	r := newTestRoom(t)
	defer func() { roomsMu.Lock(); delete(rooms, r.Code); roomsMu.Unlock() }()
	r.mu.Lock()
	r.seats[0] = &Seat{Name: "Alex", Token: newSecret()}
	r.seats[1] = &Seat{Name: "Bot", Bot: true}
	r.clients[&Client{role: "tv", seat: -1}] = true
	r.clients[&Client{role: "player", seat: 0}] = true
	r.clients[&Client{role: "player", seat: -1}] = true
	r.mu.Unlock()
	if stats.RoomsCreated.Load() != 1 {
		t.Errorf("roomsCreated = %d", stats.RoomsCreated.Load())
	}

	b, _ := json.Marshal(statsReport())
	var rep struct {
		Now map[string]int `json:"now"`
	}
	json.Unmarshal(b, &rep)
	for k, want := range map[string]int{"tvs": 1, "players": 1, "spectators": 1, "withTV": 1, "lobby": 1} {
		if rep.Now[k] < want {
			t.Errorf("now.%s = %d, want ≥ %d", k, rep.Now[k], want)
		}
	}
	// Counts only: nothing that would let someone join a room.
	if s := string(b); strings.Contains(s, r.Code) || strings.Contains(s, r.JoinKey) || strings.Contains(s, "Alex") {
		t.Error("report leaks a room code, key or name")
	}
}

func TestPublicStatsToken(t *testing.T) {
	resetStats(t)
	t.Setenv("WT_STATS_TOKEN", "")
	if publicStatsHandler() != nil {
		t.Error("route should be off without a token")
	}
	t.Setenv("WT_STATS_TOKEN", "short")
	if publicStatsHandler() != nil {
		t.Error("route should stay off with a short token")
	}
	tok := strings.Repeat("k", statsTokenMin)
	t.Setenv("WT_STATS_TOKEN", tok)
	h := publicStatsHandler()
	for _, c := range []struct {
		auth string
		code int
	}{{"", 401}, {"Bearer nope", 401}, {tok, 401}, {"Bearer " + tok, 200}} {
		req := httptest.NewRequest("GET", "/api/stats", nil)
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != c.code {
			t.Errorf("auth %q: status %d, want %d", c.auth, rec.Code, c.code)
		}
		if c.code == 200 && !strings.Contains(rec.Body.String(), `"lifetime"`) {
			t.Error("no report in the response")
		}
	}
}

func TestAdminStatsPage(t *testing.T) {
	resetStats(t)
	r := newTestRoom(t)
	defer func() { roomsMu.Lock(); delete(rooms, r.Code); roomsMu.Unlock() }()
	r.mu.Lock()
	r.seats[0] = &Seat{Name: "Alex", Token: newSecret()}
	r.seats[1] = &Seat{Name: "HastyBot", Bot: true, Level: "better"}
	r.clients[&Client{role: "tv", seat: -1}] = true
	tok := r.seats[0].Token
	r.mu.Unlock()
	web := fstest.MapFS{"stats.html": {Data: []byte("<h1>stats page</h1>")}, "static/stats.js": {Data: []byte("//js")}}
	h := adminHandler(web)
	get := func(path, accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// A browser gets the page; curl and ?format=json get JSON.
	if rec := get("/stats", "text/html,application/xhtml+xml"); !strings.Contains(rec.Body.String(), "stats page") || rec.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("browser: %q", rec.Body.String())
	}
	if rec := get("/static/stats.js", ""); rec.Body.String() != "//js" {
		t.Errorf("static: %d %q", rec.Code, rec.Body.String())
	}
	for _, c := range [][2]string{{"/stats", "*/*"}, {"/stats?format=json", "text/html"}, {"/stats?json", "text/html"}} {
		rec := get(c[0], c[1])
		var rep struct {
			Rooms   []statsRoom    `json:"rooms"`
			History map[string]any `json:"history"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatalf("%s (%s): not JSON: %v", c[0], c[1], err)
		}
		var got *statsRoom
		for i := range rep.Rooms {
			if rep.Rooms[i].Code == r.Code {
				got = &rep.Rooms[i]
			}
		}
		if got == nil || got.Seats[0] == nil || got.Seats[0].Name != "Alex" || got.Seats[1].Level != "BetterBot" || got.TVs != 1 || got.Phase != "lobby" {
			t.Fatalf("room in the admin report: %+v", got)
		}
		if s := rec.Body.String(); strings.Contains(s, r.JoinKey) || strings.Contains(s, r.TVKey) || strings.Contains(s, tok) {
			t.Error("admin report leaks a key or seat token")
		}
		if rep.History == nil {
			t.Error("no history")
		}
	}
}

func TestStatsHistory(t *testing.T) {
	dir := t.TempDir()
	statsHist.mu.Lock()
	statsHist.path, statsHist.pts = filepath.Join(dir, "history.json"), nil
	statsHist.mu.Unlock()
	t.Cleanup(func() { statsHist.mu.Lock(); statsHist.path, statsHist.pts = "", nil; statsHist.mu.Unlock() })
	now := time.Now()
	sampleHistory(now.Add(-8 * 24 * time.Hour)) // old: dropped by the next sample
	sampleHistory(now)
	if p := statsHistory(); len(p) != 1 || p[0].T != now.Unix() {
		t.Fatalf("history: %+v", p)
	}
	b, err := os.ReadFile(filepath.Join(dir, "history.json"))
	if err != nil || !strings.Contains(string(b), `"t":`) {
		t.Errorf("history file: %v %q", err, b)
	}
}

// Every counter in the struct is saved and reported under its JSON name (eachCounter is written out by hand).
func TestEveryCounterListed(t *testing.T) {
	var c counters
	seen := map[string]bool{}
	eachCounter(&c, func(name string, _ *atomic.Int64) { seen[name] = true })
	ty := reflect.TypeOf(&c).Elem()
	for i := 0; i < ty.NumField(); i++ {
		if name := strings.Split(ty.Field(i).Tag.Get("json"), ",")[0]; !seen[name] {
			t.Errorf("counter %s is missing from eachCounter", name)
		}
	}
	if len(seen) != ty.NumField() {
		t.Errorf("eachCounter lists %d counters, the struct has %d", len(seen), ty.NumField())
	}
}
