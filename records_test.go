package main

import (
	"os"
	"path/filepath"
	"testing"

	pb "github.com/domino14/macondo/gen/api/proto/macondo"
)

// finishedRoom plays a whole game with the computer's moves for both sides.
func finishedRoom(t *testing.T, seats [2]*Seat) *Room {
	t.Helper()
	r := newTestRoom(t)
	r.seats = seats
	eng, err := NewEngine("NWL23", [2]string{"A", "B"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && !eng.Over(); i++ {
		eng.BotMove(pb.BotRequest_HASTY_BOT)
	}
	if !eng.Over() {
		t.Fatal("game didn't finish")
	}
	r.m = &Match{eng: eng}
	return r
}

func resetRecords(t *testing.T) {
	t.Helper()
	recs.mu.Lock()
	recs.m, recs.path = map[string]*wtRecord{}, ""
	recs.mu.Unlock()
}

func TestRecordGame(t *testing.T) {
	resetRecords(t)
	a, b := &WooglesLink{ID: "aaaaaaaaaaaa", Username: "Ana"}, &WooglesLink{ID: "bbbbbbbbbbbb", Username: "Bo"}
	r := finishedRoom(t, [2]*Seat{{Name: "Ana", Woogles: a}, {Name: "Bo", Woogles: b}})
	r.mu.Lock()
	r.recordGameLocked()
	r.recordGameLocked() // counted once
	w := r.winnerLocked()
	s0, s1 := r.score(0), r.score(1)
	h2h := r.headToHeadLocked()
	st := r.stateFor(&Client{role: "tv", seat: -1})
	r.mu.Unlock()
	ra, rb := recs.m[a.ID], recs.m[b.ID]
	if ra == nil || rb == nil || ra.Games != 1 || rb.Games != 1 || ra.Points != s0 || rb.Points != s1 || ra.High != s0 {
		t.Fatalf("records: %+v %+v (scores %d %d)", ra, rb, s0, s1)
	}
	switch w {
	case 0:
		if ra.Wins != 1 || rb.Losses != 1 || h2h.W != 1 {
			t.Fatalf("seat 0 won: %+v %+v %+v", ra, rb, h2h)
		}
	case 1:
		if ra.Losses != 1 || rb.Wins != 1 || h2h.L != 1 {
			t.Fatalf("seat 1 won: %+v %+v %+v", ra, rb, h2h)
		}
	default:
		if ra.Draws != 1 || rb.Draws != 1 || h2h.D != 1 {
			t.Fatal("draw not counted as one")
		}
	}
	if ra.Opp[b.ID] == nil || ra.Opp[b.ID].Name != "Bo" || rb.Opp[a.ID] == nil {
		t.Fatalf("opponents: %+v %+v", ra.Opp, rb.Opp)
	}
	if st["h2h"] == nil || st["seats"].([]seatView)[0].WT == nil || st["seats"].([]seatView)[0].WT.Games != 1 {
		t.Fatalf("state: h2h %v seat %+v", st["h2h"], st["seats"].([]seatView)[0].WT)
	}
	if v := ra.view(false); v.Opp != nil || v.Bots != nil {
		t.Fatal("the shared view must not list opponents")
	}
}

func TestRecordGameSkips(t *testing.T) {
	resetRecords(t)
	same := &WooglesLink{ID: "ssssssssssss"}
	r := finishedRoom(t, [2]*Seat{{Name: "A", Woogles: same}, {Name: "B", Woogles: same}})
	r.mu.Lock()
	r.recordGameLocked()
	r.mu.Unlock()
	if len(recs.m) != 0 {
		t.Fatal("a game against your own account counted")
	}
	// Against the computer: counted under that level; the bot has no record.
	a := &WooglesLink{ID: "aaaaaaaaaaaa"}
	r = finishedRoom(t, [2]*Seat{{Name: "Ana", Woogles: a}, {Name: "BetterBot", Bot: true, Level: "better"}})
	r.mu.Lock()
	r.recordGameLocked()
	r.mu.Unlock()
	if rec := recs.m[a.ID]; rec == nil || rec.Games != 1 || rec.Bots["better"] == nil || rec.Bots["better"].W+rec.Bots["better"].L+rec.Bots["better"].D != 1 {
		t.Fatalf("bot game: %+v", recs.m[a.ID])
	}
	// A game still going doesn't count.
	r = newTestRoom(t)
	eng, _ := NewEngine("NWL23", [2]string{"A", "B"})
	r.seats, r.m = [2]*Seat{{Name: "Ana", Woogles: a}, {Name: "B"}}, &Match{eng: eng}
	r.mu.Lock()
	r.recordGameLocked()
	r.mu.Unlock()
	if recs.m[a.ID].Games != 1 || r.m.Recorded {
		t.Fatal("an unfinished game counted")
	}
}

func TestRecordsPersist(t *testing.T) {
	resetRecords(t)
	dir := t.TempDir()
	recs.mu.Lock()
	recs.path = filepath.Join(dir, "records.json")
	recs.m["aaaaaaaaaaaa"] = &wtRecord{Username: "Ana", Games: 3, Wins: 2, Losses: 1, Points: 1200}
	recs.mu.Unlock()
	saveRecords()
	if _, err := os.Stat(filepath.Join(dir, "records.json")); err != nil {
		t.Fatal(err)
	}
	resetRecords(t)
	b, _ := os.ReadFile(filepath.Join(dir, "records.json"))
	if len(b) == 0 {
		t.Fatal("empty file")
	}
	readRecords(filepath.Join(dir, "records.json"))
	if v := recordView(&WooglesLink{ID: "aaaaaaaaaaaa"}, true); v == nil || v.Games != 3 || v.Avg != 400 {
		t.Fatalf("reloaded: %+v", v)
	}
	resetRecords(t)
}

// Resigning ends the game through handle, which records it: a loss for the player who resigned.
func TestRecordResign(t *testing.T) {
	resetRecords(t)
	a, b := &WooglesLink{ID: "aaaaaaaaaaaa"}, &WooglesLink{ID: "bbbbbbbbbbbb"}
	r := newTestRoom(t)
	eng, _ := NewEngine("NWL23", [2]string{"A", "B"})
	r.seats, r.m = [2]*Seat{{Name: "Ana", Woogles: a}, {Name: "Bo", Woogles: b}}, &Match{eng: eng}
	phone := &Client{role: "player", seat: 0, send: make(chan []byte, 32)}
	r.mu.Lock()
	r.clients[phone] = true
	r.mu.Unlock()
	r.handle(phone, inMsg{T: "resign"})
	if recs.m[a.ID] == nil || recs.m[a.ID].Losses != 1 || recs.m[b.ID].Wins != 1 || recs.m[a.ID].Opp[b.ID].L != 1 {
		t.Fatalf("after resigning: %+v %+v", recs.m[a.ID], recs.m[b.ID])
	}
}
