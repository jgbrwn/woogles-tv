package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeWoogles stands in for woogles.io's API: one account, whose "About me" a test can change.
type fakeWoogles struct {
	mu    sync.Mutex
	about string
	calls int
}

const fakeID = "abcdEFGH1234ijkl"

func (f *fakeWoogles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	var req map[string]any
	json.NewDecoder(r.Body).Decode(&req)
	switch r.URL.Path {
	case "/api/user_service.ProfileService/GetProfile":
		if !strings.EqualFold(req["username"].(string), "Ana_Gram") {
			w.WriteHeader(400)
			w.Write([]byte(`{"code":"invalid_argument","message":"not found"}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"user_id": fakeID, "country_code": "ca", "about": f.about,
			"avatar_url":   "https://woogles-prod-assets.s3.amazonaws.com/ana.png",
			"ratings_json": `{"Data":{"NWL23.classic.regular":{"r":1834.4,"rd":61.2},"CSW24.classic.blitz":{"r":1500,"rd":90},"NWL23.wordsmog.regular":{"r":1000,"rd":1}}}`,
			"stats_json":   `{"Data":{"NWL23.classic.regular":{"d1":{"Games":{"t":200},"Wins":{"t":120},"Losses":{"t":78},"Draws":{"t":2},"Score":{"t":80000},"Bingos":{"t":350},"High Game":{"t":612}}}}}`})
	case "/api/user_service.ProfileService/GetBriefProfiles":
		json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{fakeID: map[string]any{
			"username": "Ana_Gram", "title": "Expert", "title_abbreviation": "EX"}}})
	default:
		w.WriteHeader(404)
	}
}

func withFakeWoogles(t *testing.T) *fakeWoogles {
	t.Helper()
	f := &fakeWoogles{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := wg
	wg = &wooglesClient{enabled: true, api: srv.URL + "/api", client: srv.Client(), key: []byte(strings.Repeat("k", 32)),
		cache: map[string]*wgEntry{}, out: newTokenBucket(100, 100)}
	t.Cleanup(func() { wg = old })
	wgLimit = newIPLimiter(1000, 1000)
	return f
}

func postJSON(t *testing.T, h http.HandlerFunc, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("POST", "/", bytes.NewReader(b)))
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestWooglesLinkFlow(t *testing.T) {
	f := withFakeWoogles(t)
	if code, out := postJSON(t, handleWooglesStart, map[string]string{"username": "nobody"}); code != 404 || !strings.Contains(out["error"].(string), "nobody") {
		t.Fatalf("unknown user: %d %v", code, out)
	}
	if code, _ := postJSON(t, handleWooglesStart, map[string]string{"username": "bad name!"}); code != 400 {
		t.Fatalf("invalid username: %d", code)
	}
	code, st := postJSON(t, handleWooglesStart, map[string]string{"username": "@ana_gram", "lexicon": "NWL23"})
	if code != 200 || st["username"] != "Ana_Gram" || st["id"] != fakeID || !strings.HasPrefix(st["code"].(string), "wtv-") {
		t.Fatalf("start: %d %v", code, st)
	}
	card := st["card"].(map[string]any)
	if card["r"] != 1834.0 || card["rk"] != "regular" || card["title"] != "EX" || card["cc"] != "ca" || card["games"] != 200.0 || card["avg"] != 400.0 {
		t.Fatalf("card: %v", card)
	}
	verify := map[string]string{"id": fakeID, "nonce": st["nonce"].(string)}
	if code, _ := postJSON(t, handleWooglesVerify, verify); code != 409 {
		t.Fatalf("verify without the code in About me: %d", code)
	}
	f.mu.Lock()
	f.about = "Hi! " + strings.ToUpper(st["code"].(string)) + " thanks"
	f.mu.Unlock()
	code, v := postJSON(t, handleWooglesVerify, verify)
	if code != 200 || v["username"] != "Ana_Gram" {
		t.Fatalf("verify: %d %v", code, v)
	}
	tok := v["token"].(string)
	if wg.linkID(tok) != fakeID {
		t.Fatal("token not accepted")
	}
	// A code is tied to its account and nonce, and expires.
	if code, _ := postJSON(t, handleWooglesVerify, map[string]string{"id": fakeID, "nonce": "1." + "x"}); code != 410 {
		t.Fatalf("expired nonce: %d", code)
	}
	other := map[string]string{"id": fakeID, "nonce": st["nonce"].(string) + "z"}
	if code, _ := postJSON(t, handleWooglesVerify, other); code != 409 {
		t.Fatalf("different nonce must need a different code: %d", code)
	}
	if code, me := postJSON(t, handleWooglesMe, map[string]string{"token": tok, "lexicon": "CSW24"}); code != 200 || me["card"].(map[string]any)["rk"] != "blitz" {
		t.Fatalf("me: %d %v", code, me)
	}
	if code, _ := postJSON(t, handleWooglesMe, map[string]string{"token": tok + "x"}); code != 401 {
		t.Fatalf("tampered token: %d", code)
	}
}

func TestWooglesTokens(t *testing.T) {
	withFakeWoogles(t)
	tok := wg.linkToken(fakeID)
	for _, bad := range []string{"", fakeID, fakeID + ".", "x." + strings.SplitN(tok, ".", 2)[1], "abcdEFGH1234ijkm." + strings.SplitN(tok, ".", 2)[1], "../../etc.x"} {
		if wg.linkID(bad) != "" {
			t.Errorf("accepted %q", bad)
		}
	}
	wg.key = []byte(strings.Repeat("z", 32)) // another server's key
	if wg.linkID(tok) != "" {
		t.Error("token from another key accepted")
	}
}

func TestWooglesSeat(t *testing.T) {
	withFakeWoogles(t)
	r := newTestRoom(t)
	phone := &Client{role: "player", seat: -1, send: make(chan []byte, 32)}
	r.mu.Lock()
	r.clients[phone] = true
	r.mu.Unlock()
	r.handle(phone, inMsg{T: "join", Seat: 0, Name: "Ana", Woogles: wg.linkToken(fakeID)})
	if l := r.seats[0].Woogles; l == nil || l.ID != fakeID {
		t.Fatalf("seat link: %+v", l)
	}
	// The profile arrives in the background; the view has the ID straight away.
	deadline := time.Now().Add(5 * time.Second)
	for {
		r.mu.Lock()
		v := r.stateFor(phone)["seats"].([]seatView)[0].WG
		r.mu.Unlock()
		if v == nil || v.ID != fakeID {
			t.Fatalf("view: %+v", v)
		}
		if v.Rating == 1834 && v.User == "Ana_Gram" && strings.HasPrefix(v.Avatar, "/api/woogles/avatar/"+fakeID) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("profile never arrived: %+v", v)
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.handle(phone, inMsg{T: "woogles", Woogles: "forged." + fakeID})
	if r.seats[0].Woogles != nil {
		t.Fatal("a forged token must clear, not keep or set, the link")
	}
	other := &Client{role: "player", seat: -1, send: make(chan []byte, 32)}
	r.handle(other, inMsg{T: "woogles", Woogles: wg.linkToken(fakeID)})
	if r.seats[0].Woogles != nil || r.seats[1] != nil {
		t.Fatal("an unseated client changed a seat")
	}
	// Bots never show a woogles.io account.
	r.handle(phone, inMsg{T: "addbot"})
	r.mu.Lock()
	bot := r.stateFor(phone)["seats"].([]seatView)[1]
	r.mu.Unlock()
	if bot.WG != nil {
		t.Fatal("bot has a woogles view")
	}
}

func TestWooglesAvatarOnlyForKnownProfiles(t *testing.T) {
	withFakeWoogles(t)
	avatarLimit = newIPLimiter(1000, 1000)
	get := func(id string) int {
		req := httptest.NewRequest("GET", "/api/woogles/avatar/"+id, nil)
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		handleWooglesAvatar(rec, req)
		return rec.Code
	}
	if get(fakeID) != 404 {
		t.Fatal("avatar served for a profile the server doesn't have")
	}
	wg.store(&wgProfile{ID: fakeID, Username: "x", Avatar: "https://evil.example/a.png"})
	if get(fakeID) != 404 {
		t.Fatal("avatar fetched from a host that isn't woogles.io's")
	}
}

func TestRatingKeyFallback(t *testing.T) {
	p := &wgProfile{Ratings: map[string]wgRating{"NWL23.classic.rapid": {R: 1700}, "NWL23.classic.blitz": {R: 1600}}}
	if k, tc := ratingKey(p, "NWL23"); k != "NWL23.classic.rapid" || tc != "rapid" {
		t.Fatalf("got %s %s", k, tc)
	}
	if k, _ := ratingKey(p, "CSW24"); k != "" {
		t.Fatal("no CSW24 rating expected")
	}
}
