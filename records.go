package main

// Woogles-TV records: wins, losses and a few stats from games played here. Players who linked their woogles.io
// account (woogles.go) have theirs kept on the server, by woogles.io ID, so it follows them to any phone
// (records.json in the data directory). Everyone else's record is kept on their own phone (play.js) and never sent
// anywhere. Nothing here goes to woogles.io.
//
// A game counts once it is finished: played out, won on time, or resigned. "End game for everyone" doesn't count.
// A game between two seats linked to the same account doesn't count either.

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type wtTally struct {
	W int `json:"w"`
	L int `json:"l"`
	D int `json:"d"`
}

func (t *wtTally) add(result int) { // 1 win, 0 draw, -1 loss
	switch result {
	case 1:
		t.W++
	case -1:
		t.L++
	default:
		t.D++
	}
}

type wtOpp struct {
	Name string `json:"name"`
	wtTally
}

type wtRecord struct {
	Username string              `json:"username"`
	Games    int                 `json:"games"`
	Wins     int                 `json:"wins"`
	Losses   int                 `json:"losses"`
	Draws    int                 `json:"draws"`
	Points   int                 `json:"points"` // own final scores, summed
	Bingos   int                 `json:"bingos"`
	High     int                 `json:"high"`
	Bots     map[string]*wtTally `json:"bots,omitempty"` // by computer level
	Opp      map[string]*wtOpp   `json:"opp,omitempty"`  // linked opponents, by woogles.io ID
	First    time.Time           `json:"first"`
	Last     time.Time           `json:"last"`
}

// wtView is a record as the pages get it.
type wtView struct {
	Games  int            `json:"games"`
	Wins   int            `json:"wins"`
	Losses int            `json:"losses"`
	Draws  int            `json:"draws"`
	Avg    int            `json:"avg"`
	Bingos float64        `json:"bpg"`
	High   int            `json:"hi"`
	Bots   map[string]any `json:"bots,omitempty"` // only in the player's own copy
	Opp    []any          `json:"opp,omitempty"`  // ditto
}

const wtMaxRecords = 20000

var recs = struct {
	mu    sync.Mutex
	m     map[string]*wtRecord
	path  string
	dirty chan struct{}
}{m: map[string]*wtRecord{}, dirty: make(chan struct{}, 1)}

// loadRecords reads records.json and starts the writer that saves changes.
func loadRecords(dataDir string) {
	n := readRecords(filepath.Join(dataDir, "records.json"))
	slog.Info("records restored", "count", n)
	go func() {
		for range recs.dirty {
			saveRecords()
			time.Sleep(2 * time.Second) // at most one write every 2 s
		}
	}()
}

func readRecords(path string) int {
	recs.mu.Lock()
	defer recs.mu.Unlock()
	recs.path, recs.m = path, map[string]*wtRecord{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &recs.m); err != nil || recs.m == nil {
			slog.Warn("records: can't read records.json; starting a new one", "err", err)
			recs.m = map[string]*wtRecord{}
		}
	}
	return len(recs.m)
}

func saveRecords() {
	recs.mu.Lock()
	path := recs.path
	b, err := json.Marshal(recs.m)
	recs.mu.Unlock()
	if path == "" || err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		slog.Error("records: save", "err", err)
		return
	}
	os.Rename(tmp, path)
}

func recordsChanged() {
	select {
	case recs.dirty <- struct{}{}:
	default:
	}
}

// recordGameLocked adds a finished game to the linked players' records. Call it once the scores are final; the
// match remembers it was counted, so calling it again (or after a restart) does nothing.
func (r *Room) recordGameLocked() {
	if r.m == nil || r.m.Recorded || !r.overLocked() {
		return
	}
	r.m.Recorded = true
	link := func(i int) *WooglesLink {
		if s := r.seats[i]; s != nil && !s.Bot && s.Woogles != nil {
			return s.Woogles
		}
		return nil
	}
	if a, b := link(0), link(1); a == nil && b == nil || a != nil && b != nil && a.ID == b.ID {
		return
	}
	stats.GamesRecorded.Add(1)
	winner := r.winnerLocked()
	bingos := [2]int{}
	for _, ev := range r.m.eng.Log() {
		if ev.Bingo {
			bingos[r.order[ev.Player]]++
		}
	}
	now := time.Now()
	recs.mu.Lock()
	defer recs.mu.Unlock()
	for i := 0; i < 2; i++ {
		l := link(i)
		if l == nil {
			continue
		}
		rec := recs.m[l.ID]
		if rec == nil {
			if len(recs.m) >= wtMaxRecords {
				continue
			}
			rec = &wtRecord{First: now}
			recs.m[l.ID] = rec
		}
		if name := wgName(l); name != "" {
			rec.Username = name
		}
		result := 0
		if winner == i {
			result = 1
		} else if winner == 1-i {
			result = -1
		}
		rec.Games++
		switch result {
		case 1:
			rec.Wins++
		case -1:
			rec.Losses++
		default:
			rec.Draws++
		}
		score := r.score(i)
		rec.Points += score
		rec.Bingos += bingos[i]
		if score > rec.High {
			rec.High = score
		}
		rec.Last = now
		if o := r.seats[1-i]; o != nil && o.Bot {
			if rec.Bots == nil {
				rec.Bots = map[string]*wtTally{}
			}
			lv := botLevelFor(o)
			if rec.Bots[lv] == nil {
				rec.Bots[lv] = &wtTally{}
			}
			rec.Bots[lv].add(result)
		} else if ol := link(1 - i); ol != nil {
			if rec.Opp == nil {
				rec.Opp = map[string]*wtOpp{}
			}
			if rec.Opp[ol.ID] == nil {
				rec.Opp[ol.ID] = &wtOpp{}
			}
			if name := wgName(ol); name != "" {
				rec.Opp[ol.ID].Name = name
			}
			rec.Opp[ol.ID].add(result)
		}
	}
	recordsChanged()
}

// wgName is a linked account's current username (from its profile if the server has it).
func wgName(l *WooglesLink) string {
	wg.mu.Lock()
	defer wg.mu.Unlock()
	if e := wg.cache[l.ID]; e != nil && e.p != nil {
		return e.p.Username
	}
	return l.Username
}

func (rec *wtRecord) view(full bool) *wtView {
	v := &wtView{Games: rec.Games, Wins: rec.Wins, Losses: rec.Losses, Draws: rec.Draws, High: rec.High}
	if rec.Games > 0 {
		v.Avg = int(math.Round(float64(rec.Points) / float64(rec.Games)))
		v.Bingos = math.Round(float64(rec.Bingos)/float64(rec.Games)*100) / 100
	}
	if full {
		if len(rec.Bots) > 0 {
			v.Bots = map[string]any{}
			for k, t := range rec.Bots {
				v.Bots[k] = t
			}
		}
		opp := make([]*wtOpp, 0, len(rec.Opp))
		for _, o := range rec.Opp {
			opp = append(opp, o)
		}
		sort.Slice(opp, func(a, b int) bool {
			ga, gb := opp[a].W+opp[a].L+opp[a].D, opp[b].W+opp[b].L+opp[b].D
			return ga > gb || ga == gb && opp[a].Name < opp[b].Name
		})
		for i, o := range opp {
			if i == 10 {
				break
			}
			v.Opp = append(v.Opp, o)
		}
	}
	return v
}

// recordView is a linked player's record for the pages (nil before their first counted game).
func recordView(l *WooglesLink, full bool) *wtView {
	if l == nil {
		return nil
	}
	recs.mu.Lock()
	defer recs.mu.Unlock()
	if rec := recs.m[l.ID]; rec != nil && rec.Games > 0 {
		return rec.view(full)
	}
	return nil
}

// headToHead is the two seated players' record against each other, from seat 0's side, if both are linked.
func (r *Room) headToHeadLocked() *wtTally {
	a, b := r.seats[0], r.seats[1]
	if a == nil || b == nil || a.Bot || b.Bot || a.Woogles == nil || b.Woogles == nil || a.Woogles.ID == b.Woogles.ID {
		return nil
	}
	recs.mu.Lock()
	defer recs.mu.Unlock()
	if rec := recs.m[a.Woogles.ID]; rec != nil && rec.Opp[b.Woogles.ID] != nil {
		t := rec.Opp[b.Woogles.ID].wtTally
		return &t
	}
	return nil
}

// POST /api/records/reset {token}: a linked player wipes their own record.
func handleRecordsReset(w http.ResponseWriter, r *http.Request) {
	if !wgGuard(w, r) {
		return
	}
	var req struct{ Token string }
	if !readJSON(w, r, &req) {
		return
	}
	id := wg.linkID(req.Token)
	if id == "" {
		writeJSON(w, 401, map[string]string{"error": "This phone's link has expired — link your account again"})
		return
	}
	recs.mu.Lock()
	delete(recs.m, id)
	recs.mu.Unlock()
	recordsChanged()
	writeJSON(w, 200, map[string]bool{"ok": true})
}
