package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValidName(t *testing.T) {
	for in, want := range map[string]string{
		"Alex":                       "Alex",
		"  Sam  ":                    "Sam",
		"Jo\u200bdy":                 "Jody",     // zero-width space
		"\u202eevil":                 "evil",     // right-to-left override
		"\u2066Ann\u2069":            "Ann",      // bidi isolates
		"\ufeffBo\u00ad":             "Bo",       // byte-order mark, soft hyphen
		"Ra\u0085y":                  "Ray",      // C1 control
		"\u200b \u200b":              "Player 2", // nothing visible left
		"Zoë 😀":                      "Zoë 😀",    // letters and emoji stay
		"ABCDEFGHIJKLMNOPQRSTUVWXYZ": "ABCDEFGHIJKLMNOP",
		"<script>alert(1)</script>":  "<script>alert(1)", // cut to 16; pages escape names when they show them
		"\x00\x1b[31mred":            "[31mred",
	} {
		if got := validName(in, 1); got != want {
			t.Errorf("validName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPublicAddr(t *testing.T) {
	for host, want := range map[string]bool{
		"93.184.215.14": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.9": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.100.100.100": false, // shared address space (carrier NAT, Tailscale)
		"0.0.0.0":         false, "198.18.0.1": false, "240.0.0.1": false, "255.255.255.255": false, "224.0.0.1": false,
		"::1": false, "fd00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false,
		"64:ff9b::a00:1": false, "2002:a00:1::1": false, "not-an-ip": false, "": false,
	} {
		if got := publicAddr(host); got != want {
			t.Errorf("publicAddr(%q) = %v, want %v", host, got, want)
		}
	}
}

// A full room table makes space by dropping the oldest room nobody ever used, never one that was used.
func TestRoomTableFull(t *testing.T) {
	if err := initEngine("./data"); err != nil {
		t.Fatal(err)
	}
	roomsDir = ""
	roomsMu.Lock()
	saved := rooms
	rooms = map[string]*Room{}
	roomsMu.Unlock()
	t.Cleanup(func() { roomsMu.Lock(); rooms = saved; roomsMu.Unlock() })

	old := time.Now().Add(-time.Hour)
	var unused, played, watched *Room
	for i := 0; i < maxRooms; i++ {
		r, err := createRoom("http://x", RoomLook{})
		if err != nil {
			t.Fatal(err)
		}
		r.lastUsed = old.Add(time.Duration(i) * time.Second)
		switch i {
		case 0: // the oldest of all: a played game
			r.gameNo, played = 1, r
		case 1: // a TV is showing it
			r.clients[&Client{role: "tv", seat: -1}] = true
			watched = r
		case 2: // the oldest unused room
			unused = r
		}
	}
	if _, err := createRoom("http://x", RoomLook{}); err != nil {
		t.Fatalf("a full table of old unused rooms should make space: %v", err)
	}
	if getRoom(unused.Code) != nil || !unused.deleted {
		t.Error("the oldest unused room should have made way")
	}
	if getRoom(played.Code) == nil || getRoom(watched.Code) == nil {
		t.Error("a used room was removed")
	}

	// Fresh rooms (inside the grace period) are never dropped: the table is simply full.
	roomsMu.Lock()
	for _, r := range rooms {
		r.lastUsed = time.Now()
	}
	roomsMu.Unlock()
	if _, err := createRoom("http://x", RoomLook{}); err != errTooManyRooms {
		t.Errorf("full table of fresh rooms: err %v, want errTooManyRooms", err)
	}
}

func TestConnCounter(t *testing.T) {
	c := newConnCounter(2)
	if !c.acquire("a") || !c.acquire("a") || c.acquire("a") {
		t.Fatal("the cap should allow 2 and refuse the 3rd")
	}
	if !c.acquire("b") {
		t.Fatal("another IP has its own count")
	}
	c.release("a")
	if !c.acquire("a") {
		t.Fatal("a released connection frees its place")
	}
	c.release("a")
	c.release("a")
	c.release("b")
	if len(c.n) != 0 {
		t.Errorf("counts left behind: %v", c.n)
	}
}

// A body that trickles in is cut off; once the body is read, a long response isn't.
func TestReadBodyWithin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		done := readBodyWithin(w, 300*time.Millisecond)
		_, err := io.ReadAll(r.Body)
		done(err)
		if err != nil {
			return
		}
		time.Sleep(600 * time.Millisecond) // longer than the body deadline, like streamed speech
		if r.Context().Err() != nil {
			w.WriteHeader(500)
			return
		}
		w.Write([]byte("full answer"))
	}))
	defer srv.Close()

	resp, err := http.Post(srv.URL, "application/json", strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(b) != "full answer" {
		t.Fatalf("normal request: %d %q", resp.StatusCode, b)
	}

	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{")
	start := time.Now()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, err = bufio.NewReader(conn).ReadString('\n') // the server gives up and closes
	if err == nil && time.Since(start) > 4*time.Second {
		t.Fatal("a stalled body kept the connection open")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("stalled body cut off after %v, want about 300ms", time.Since(start))
	}
}

// The messages a TV or phone may send. Adding a message type means reviewing who may send it and what it
// changes, then adding it here.
var reviewedMessages = []string{"addbot", "define", "end", "exchange", "hold", "join", "leave", "linktv", "pass", "pause",
	"play", "preview", "quiet", "removebot", "resign", "resume", "review", "settings", "start", "tvprefs", "woogles"}

func TestMessageSurface(t *testing.T) {
	src, err := os.ReadFile("room.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	start := strings.Index(s, "func (r *Room) handle(cl *Client, m inMsg) {")
	end := strings.Index(s[start:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("handle not found")
	}
	body := s[start : start+end]
	// Only the outer switch on m.T; the inner one (play/pass/exchange) repeats names already listed.
	var got []string
	for _, line := range strings.Split(body, "\n") {
		if m := regexp.MustCompile(`^\tcase (".*"):`).FindStringSubmatch(line); m != nil {
			for _, q := range strings.Split(m[1], ",") {
				got = append(got, strings.Trim(strings.TrimSpace(q), `"`))
			}
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, reviewedMessages) {
		t.Errorf("message types changed:\n got  %v\n want %v\nreview the new ones (who may send them, what they change) and update reviewedMessages", got, reviewedMessages)
	}
}

// Random, malformed and out-of-turn messages from every kind of client never crash a handler or break a game.
func TestFuzzMessages(t *testing.T) {
	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	r := newTestRoom(t)
	defer func() { roomsMu.Lock(); delete(rooms, r.Code); roomsMu.Unlock() }()
	mk := func(role string, seat int) *Client {
		return &Client{role: role, seat: seat, send: make(chan []byte, 1<<16)}
	}
	p0, p1, tv, watcher := mk("player", 0), mk("player", 1), mk("tv", -1), mk("player", -1)
	r.handle(p0, inMsg{T: "join", Seat: 0, Name: "Alex"})
	r.handle(p1, inMsg{T: "join", Seat: 1, Name: "Sam"})
	r.handle(p0, inMsg{T: "start"})
	if !r.playingLocked() {
		t.Fatal("the game didn't start")
	}
	clients := []*Client{p0, p1, tv, watcher}
	rng := rand.New(rand.NewPCG(1, 2))
	ints := []int{-1 << 31, -2, -1, 0, 1, 2, 7, 14, 15, 99, 1 << 30}
	strs := []string{"", "A", "?", "ZZZZZZZZ", "abc", "\x00", "é", strings.Repeat("Q", 300), "../../etc/passwd", "<b>", "NWL23", "CSW24", "midnight", "off"}
	pick := func(xs []string) string { return xs[rng.IntN(len(xs))] }
	pint := func() *int {
		if rng.IntN(4) == 0 {
			return nil
		}
		v := ints[rng.IntN(len(ints))]
		return &v
	}
	types := append(slices.Clone(reviewedMessages), "", "bogus", "PLAY", "state")
	for i := 0; i < 4000; i++ {
		m := inMsg{T: pick(types), Name: pick(strs), Seat: ints[rng.IntN(len(ints))], Letters: pick(strs), Lexicon: pick(strs),
			TimeMin: pint(), Theme: pick(strs), Bot: pick(strs), Code: pick(strs), Move: pint(), Music: pick(strs),
			Station: pint(), BotSpeed: pick(strs), MusicVol: pick(strs), Op: pick([]string{"open", "step", "still", "close", "x"}),
			Pos: pint(), Game: ints[rng.IntN(len(ints))], N: pint()}
		if m.T == "start" || m.T == "end" || m.T == "resign" || m.T == "leave" || m.T == "join" {
			if rng.IntN(5) != 0 { // keep a game going most of the time
				continue
			}
		}
		for n := rng.IntN(9); n > 0; n-- {
			m.Tiles = append(m.Tiles, Tile{R: ints[rng.IntN(len(ints))], C: ints[rng.IntN(len(ints))], L: pick(strs), Blank: rng.IntN(2) == 0})
		}
		cl := clients[rng.IntN(len(clients))]
		r.handle(cl, m)
		if !r.playingLocked() && rng.IntN(3) == 0 { // a game ended: sit down again and start another
			r.handle(p0, inMsg{T: "join", Seat: 0, Name: "Alex"})
			r.handle(p1, inMsg{T: "join", Seat: 1, Name: "Sam"})
			r.handle(p0, inMsg{T: "start"})
		}
	}
	if strings.Contains(logBuf.String(), "panic in handler") {
		i := strings.Index(logBuf.String(), "panic in handler")
		t.Fatalf("a message crashed its handler: %s", logBuf.String()[i:min(len(logBuf.String()), i+400)])
	}
	// Whatever happened, the room still describes itself sensibly to everyone.
	for _, cl := range clients {
		b, err := json.Marshal(r.stateFor(cl))
		if err != nil || !bytes.Contains(b, []byte(`"t":"state"`)) {
			t.Fatalf("state after fuzzing: %v %.200s", err, b)
		}
	}
	for _, s := range r.seats {
		if s != nil && s.Name != validName(s.Name, 0) {
			t.Errorf("seat name %q wasn't cleaned", s.Name)
		}
	}
}
