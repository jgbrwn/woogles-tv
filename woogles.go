package main

// Woogles.io accounts (optional). A player can link this phone to their woogles.io account, and the TV and phones
// then show their avatar, flag, title, rating and a few stats from their public woogles.io profile. Nothing is ever
// sent to woogles.io: games here don't count there, and Woogles-TV never sees a woogles.io password.
//
// Proving the account is yours: the phone asks for a short code (wtv-xxxxxx), the player adds it to their "Player bio" on
// their woogles.io profile, and the server reads their public profile and looks for it. The server then gives the
// phone a signed link token (the woogles.io user ID plus an HMAC), which it sends with each join. No accounts are
// stored here; the key that signs the tokens lives in the data directory (woogles-link.key).
//
// Woogles.io doesn't let browsers on other sites call it, so the server fetches profiles (keeping each for an hour)
// and serves avatars itself; players' devices only ever talk to this server.
//
// Config: WT_WOOGLES=off turns the feature off; WT_WOOGLES_API overrides https://woogles.io/api (tests).

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// WooglesLink is a seat's linked woogles.io account. Username is the one known when it was linked, shown until the
// profile has been fetched (the ID is what counts: woogles.io usernames can change).
type WooglesLink struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type wgRating struct {
	R  float64 `json:"r"`
	RD float64 `json:"rd"`
}

// wgProfile is the part of a public woogles.io profile shown here: ratings and stats only for the word lists this
// server offers, classic games.
type wgProfile struct {
	ID        string
	Username  string
	Country   string
	Title     string // abbreviation, e.g. "GM"
	TitleName string // e.g. "Grandmaster"
	Avatar    string // woogles.io's URL (served to players through /api/woogles/avatar)
	Ratings   map[string]wgRating
	Stats     map[string]map[string]float64 // rating key -> stat -> total
}

// wgView is what the pages get for a linked seat (and the phone's own card).
type wgView struct {
	User      string  `json:"u"`
	ID        string  `json:"id"`
	Avatar    string  `json:"av,omitempty"` // a path on this server
	Country   string  `json:"cc,omitempty"`
	Title     string  `json:"title,omitempty"`
	TitleName string  `json:"titleName,omitempty"`
	Rating    int     `json:"r,omitempty"`
	RD        int     `json:"rd,omitempty"`
	Kind      string  `json:"rk,omitempty"` // which rating: regular, rapid or blitz
	Games     int     `json:"games,omitempty"`
	Wins      int     `json:"wins,omitempty"`
	Losses    int     `json:"losses,omitempty"`
	Draws     int     `json:"draws,omitempty"`
	Avg       int     `json:"avg,omitempty"` // average score
	Bingos    float64 `json:"bpg,omitempty"` // bingos per game
	High      int     `json:"hi,omitempty"`  // highest game
}

type wgEntry struct {
	p        *wgProfile
	at       time.Time // when p was fetched
	tried    time.Time // last fetch attempt
	loading  bool
	avatar   []byte
	avatarCT string
	avatarOf string // the URL avatar was fetched from
}

type wooglesClient struct {
	enabled  bool
	api      string
	client   *http.Client
	key      []byte
	mu       sync.Mutex
	cache    map[string]*wgEntry // by woogles.io user ID
	out      *tokenBucket        // requests to woogles.io, all players
	onUpdate func(id string)     // a profile arrived (rooms showing it repaint)
}

const (
	wgTTL        = time.Hour
	wgRetry      = 10 * time.Minute
	wgCodeTTL    = 30 * time.Minute
	wgUserAgent  = "Woogles-TV (+https://github.com/jgbrwn/woogles-tv)"
	wgMaxAvatar  = 1 << 20
	wgCacheLimit = 5000
)

var errWGNotFound = errors.New("not found")
var errWGBusy = errors.New("Woogles.io lookups are busy — try again in a minute")
var errWGDown = errors.New("Couldn't reach woogles.io — try again later")

var wg = newWooglesClient()

func newWooglesClient() *wooglesClient {
	api := strings.TrimRight(os.Getenv("WT_WOOGLES_API"), "/")
	if api == "" {
		api = "https://woogles.io/api"
	}
	key := make([]byte, 32)
	rand.Read(key)
	return &wooglesClient{
		enabled: !strings.EqualFold(os.Getenv("WT_WOOGLES"), "off"),
		api:     api,
		client:  &http.Client{Timeout: 8 * time.Second},
		key:     key,
		cache:   map[string]*wgEntry{},
		out:     newTokenBucket(0.5, 30), // ~30 a minute after a burst of 30
	}
}

func init() { wg.onUpdate = wooglesUpdated }

// initWoogles loads the key that signs link tokens from the data directory, creating it on first start, so links
// keep working across restarts.
func initWoogles(dataDir string) {
	if !wg.enabled {
		return
	}
	path := filepath.Join(dataDir, "woogles-link.key")
	if b, err := os.ReadFile(path); err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) >= 32 {
			wg.key = k
			return
		}
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(wg.key)+"\n"), 0o600); err != nil {
		slog.Warn("woogles: can't save the link key; links will need redoing after a restart", "err", err)
	}
}

func (c *wooglesClient) mac(parts ...string) []byte {
	h := hmac.New(sha256.New, c.key)
	h.Write([]byte(strings.Join(parts, "\x00")))
	return h.Sum(nil)
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// verifyCode is the code a player puts in their woogles.io profile: derived from the account and a nonce, so the
// server needs to remember nothing between "start" and "verify".
func (c *wooglesClient) verifyCode(id, nonce string) string {
	return "wtv-" + strings.ToLower(b32.EncodeToString(c.mac("verify", id, nonce))[:6])
}

func (c *wooglesClient) linkToken(id string) string {
	return id + "." + base64.RawURLEncoding.EncodeToString(c.mac("link", id)[:18])
}

// linkID returns the woogles.io user ID a link token stands for, or "" if it isn't one of ours.
func (c *wooglesClient) linkID(token string) string {
	id, _, ok := strings.Cut(token, ".")
	if !c.enabled || !ok || !validWGID(id) || !hmac.Equal([]byte(token), []byte(c.linkToken(id))) {
		return ""
	}
	return id
}

// link turns a token from a phone into a seat's link (nil if there's no valid token).
func (c *wooglesClient) link(token string) *WooglesLink {
	id := c.linkID(token)
	if id == "" {
		return nil
	}
	l := &WooglesLink{ID: id}
	c.mu.Lock()
	if e := c.cache[id]; e != nil && e.p != nil {
		l.Username = e.p.Username
	}
	c.mu.Unlock()
	return l
}

func validWGID(id string) bool {
	if len(id) < 8 || len(id) > 40 {
		return false
	}
	for _, r := range id {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// validWGUsername follows woogles.io's own rules: 3 to 20 letters, digits, periods, hyphens or underscores.
func validWGUsername(u string) bool {
	if len(u) < 3 || len(u) > 20 {
		return false
	}
	for _, r := range u {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_') {
			return false
		}
	}
	return true
}

// call makes one request to woogles.io's API (Connect protocol, JSON).
func (c *wooglesClient) call(ctx context.Context, method string, req, out any) error {
	if !c.out.allow() {
		stats.WGBusy.Add(1)
		return errWGBusy
	}
	stats.WGFetches.Add(1)
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, "POST", c.api+"/user_service."+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("User-Agent", wgUserAgent)
	resp, err := c.client.Do(hr)
	if err != nil {
		stats.WGFailures.Add(1)
		return errWGDown
	}
	defer resp.Body.Close()
	if resp.StatusCode == 400 || resp.StatusCode == 404 { // an unknown username is "invalid_argument"
		return errWGNotFound
	}
	if resp.StatusCode != 200 {
		stats.WGFailures.Add(1)
		return errWGDown
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
		stats.WGFailures.Add(1)
		return errWGDown
	}
	return nil
}

type wgProfileResp struct {
	CountryCode string `json:"country_code"`
	About       string `json:"about"`
	RatingsJSON string `json:"ratings_json"`
	StatsJSON   string `json:"stats_json"`
	UserID      string `json:"user_id"`
	AvatarURL   string `json:"avatar_url"`
}

// profile fetches a public profile by username, returning it with its bio (woogles.io's "about" field, "Player bio" in its settings) for verifying.
func (c *wooglesClient) profile(ctx context.Context, username string) (*wgProfile, string, error) {
	var pr wgProfileResp
	if err := c.call(ctx, "ProfileService/GetProfile", map[string]string{"username": username}, &pr); err != nil {
		return nil, "", err
	}
	if !validWGID(pr.UserID) {
		return nil, "", errWGNotFound
	}
	p := &wgProfile{ID: pr.UserID, Username: username, Country: pr.CountryCode, Avatar: pr.AvatarURL,
		Ratings: map[string]wgRating{}, Stats: map[string]map[string]float64{}}
	ours := func(k string) bool {
		for _, l := range Lexicons {
			if strings.HasPrefix(k, l+".classic.") {
				return true
			}
		}
		return false
	}
	var rj struct {
		Data map[string]wgRating `json:"Data"`
	}
	if json.Unmarshal([]byte(pr.RatingsJSON), &rj) == nil {
		for k, v := range rj.Data {
			if ours(k) {
				p.Ratings[k] = v
			}
		}
	}
	var sj struct {
		Data map[string]struct {
			D1 map[string]struct {
				T float64 `json:"t"`
			} `json:"d1"`
		} `json:"Data"`
	}
	if json.Unmarshal([]byte(pr.StatsJSON), &sj) == nil {
		for k, v := range sj.Data {
			if !ours(k) {
				continue
			}
			m := map[string]float64{}
			for _, name := range []string{"Games", "Wins", "Losses", "Draws", "Score", "Bingos", "High Game"} {
				if x, ok := v.D1[name]; ok {
					m[name] = x.T
				}
			}
			p.Stats[k] = m
		}
	}
	return p, pr.About, nil
}

type wgBrief struct {
	Username     string `json:"username"`
	CountryCode  string `json:"country_code"`
	AvatarURL    string `json:"avatar_url"`
	Title        string `json:"title"`
	Abbreviation string `json:"title_abbreviation"`
}

// brief fetches the short profile for a user ID: their current username and title.
func (c *wooglesClient) brief(ctx context.Context, id string) (*wgBrief, error) {
	var br struct {
		Response map[string]*wgBrief `json:"response"`
	}
	if err := c.call(ctx, "ProfileService/GetBriefProfiles", map[string][]string{"user_ids": {id}}, &br); err != nil {
		return nil, err
	}
	b := br.Response[id]
	if b == nil || !validWGUsername(b.Username) {
		return nil, errWGNotFound
	}
	return b, nil
}

// fetch gets a full profile by ID (current username first, then the profile), with its bio.
func (c *wooglesClient) fetch(ctx context.Context, id string) (*wgProfile, string, error) {
	b, err := c.brief(ctx, id)
	if err != nil {
		return nil, "", err
	}
	p, about, err := c.profile(ctx, b.Username)
	if err != nil {
		return nil, "", err
	}
	if p.ID != id {
		return nil, "", errWGNotFound
	}
	p.Title, p.TitleName = b.Abbreviation, b.Title
	return p, about, nil
}

func (c *wooglesClient) store(p *wgProfile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) > wgCacheLimit { // crude cap: start over
		c.cache = map[string]*wgEntry{}
	}
	e := c.cache[p.ID]
	if e == nil {
		e = &wgEntry{}
		c.cache[p.ID] = e
	}
	e.p, e.at, e.tried = p, time.Now(), time.Now()
}

// refresh fetches a profile in the background unless it's fresh, already loading, or failed recently.
// Call with c.mu held.
func (c *wooglesClient) refreshLocked(id string) {
	e := c.cache[id]
	if e == nil {
		e = &wgEntry{}
		c.cache[id] = e
	}
	if e.loading || e.p != nil && time.Since(e.at) < wgTTL || time.Since(e.tried) < wgRetry && !e.tried.IsZero() {
		return
	}
	e.loading, e.tried = true, time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		p, _, err := c.fetch(ctx, id)
		c.mu.Lock()
		e.loading = false
		if err == nil {
			e.p, e.at = p, time.Now()
		}
		c.mu.Unlock()
		if err == nil && c.onUpdate != nil {
			c.onUpdate(id)
		} else if err != nil && !errors.Is(err, errWGNotFound) {
			slog.Debug("woogles profile", "err", err)
		}
	}()
}

// ratingKey picks the rating to show for a game in this word list. Woogles.io counts games of more than 14 minutes
// per side as "regular", which covers every Woogles-TV game, timed (15 minutes and up) or untimed; players without
// a regular rating get their rapid or blitz one, labelled.
func ratingKey(p *wgProfile, lexicon string) (string, string) {
	for _, tc := range []string{"regular", "rapid", "blitz"} {
		k := lexicon + ".classic." + tc
		if _, ok := p.Ratings[k]; ok {
			return k, tc
		}
	}
	return "", ""
}

func (p *wgProfile) view(lexicon string) wgView {
	v := wgView{User: p.Username, ID: p.ID, Country: p.Country, Title: p.Title, TitleName: p.TitleName}
	if p.Avatar != "" {
		sum := sha256.Sum256([]byte(p.Avatar))
		v.Avatar = "/api/woogles/avatar/" + url.PathEscape(p.ID) + "?v=" + hex.EncodeToString(sum[:4])
	}
	if k, tc := ratingKey(p, lexicon); k != "" {
		r := p.Ratings[k]
		v.Rating, v.RD, v.Kind = int(math.Round(r.R)), int(math.Round(r.RD)), tc
		if st := p.Stats[k]; st != nil && st["Games"] > 0 {
			g := st["Games"]
			v.Games, v.Wins, v.Losses, v.Draws = int(g), int(st["Wins"]), int(st["Losses"]), int(st["Draws"])
			v.Avg = int(math.Round(st["Score"] / g))
			v.Bingos = math.Round(st["Bingos"]/g*100) / 100
			v.High = int(st["High Game"])
		}
	}
	return v
}

// view is a linked seat's woogles.io details for the pages. It never waits: a profile that isn't here (or is old)
// is fetched in the background, and the rooms showing it repaint when it arrives.
func (c *wooglesClient) view(l *WooglesLink, lexicon string) *wgView {
	if l == nil || !c.enabled {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshLocked(l.ID)
	if e := c.cache[l.ID]; e != nil && e.p != nil {
		v := e.p.view(lexicon)
		return &v
	}
	return &wgView{User: l.Username, ID: l.ID}
}

// ensure returns a profile, fetching it now if it isn't here (for the phone's own card).
func (c *wooglesClient) ensure(ctx context.Context, id string) (*wgProfile, error) {
	c.mu.Lock()
	if e := c.cache[id]; e != nil && e.p != nil && time.Since(e.at) < wgTTL {
		p := e.p
		c.mu.Unlock()
		return p, nil
	}
	c.mu.Unlock()
	p, _, err := c.fetch(ctx, id)
	if err != nil {
		return nil, err
	}
	c.store(p)
	return p, nil
}

// wooglesUpdated repaints the rooms where a player with this woogles.io account is seated.
func wooglesUpdated(id string) {
	roomsMu.Lock()
	list := make([]*Room, 0, len(rooms))
	for _, r := range rooms {
		list = append(list, r)
	}
	roomsMu.Unlock()
	for _, r := range list {
		r.mu.Lock()
		for _, s := range r.seats {
			if s != nil && s.Woogles != nil && s.Woogles.ID == id {
				for c := range r.clients {
					sendJSON(c, r.stateFor(c))
				}
				break
			}
		}
		r.mu.Unlock()
	}
}

// ---- HTTP: linking an account from a phone ----

var wgLimit = newIPLimiter(12, 12)      // link requests per IP (each can cost woogles.io lookups)
var avatarLimit = newIPLimiter(120, 60) // avatar images per IP

func wgLexicon(l string) string {
	for _, x := range Lexicons {
		if x == l {
			return x
		}
	}
	return Lexicons[0]
}

func wgError(w http.ResponseWriter, err error, notFound string) {
	switch {
	case errors.Is(err, errWGNotFound):
		writeJSON(w, 404, map[string]string{"error": notFound})
	case errors.Is(err, errWGBusy):
		writeJSON(w, 429, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, 502, map[string]string{"error": errWGDown.Error()})
	}
}

func wgGuard(w http.ResponseWriter, r *http.Request) bool {
	if !wg.enabled {
		writeJSON(w, 404, map[string]string{"error": "Woogles.io accounts are turned off on this server"})
		return false
	}
	if !wgLimit.allow(clientIP(r)) {
		stats.LimitWoogles.Add(1)
		writeJSON(w, 429, map[string]string{"error": "Too many tries — wait a minute"})
		return false
	}
	return true
}

// POST /api/woogles/start {username, lexicon}: finds the account and hands out the code to put in its profile.
func handleWooglesStart(w http.ResponseWriter, r *http.Request) {
	if !wgGuard(w, r) {
		return
	}
	var req struct{ Username, Lexicon string }
	if !readJSON(w, r, &req) {
		return
	}
	name := strings.TrimPrefix(strings.TrimSpace(req.Username), "@")
	if !validWGUsername(name) {
		writeJSON(w, 400, map[string]string{"error": "That isn't a woogles.io username"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	notFound := fmt.Sprintf("No woogles.io player is called %s", name)
	p, _, err := wg.profile(ctx, name)
	if err != nil {
		wgError(w, err, notFound)
		return
	}
	p, _, err = wg.fetch(ctx, p.ID) // the username as woogles.io writes it, and the title
	if err != nil {
		wgError(w, err, notFound)
		return
	}
	wg.store(p)
	stats.WGLinkStarts.Add(1)
	exp := time.Now().Add(wgCodeTTL)
	nonce := strconv.FormatInt(exp.Unix(), 10) + "." + newSecret()[:10]
	writeJSON(w, 200, map[string]any{"id": p.ID, "username": p.Username, "nonce": nonce, "code": wg.verifyCode(p.ID, nonce),
		"expires": exp.UnixMilli(), "card": p.view(wgLexicon(req.Lexicon))})
}

// POST /api/woogles/verify {id, nonce, lexicon}: reads the profile again and, if the code is in their Player bio, gives
// the phone its link token.
func handleWooglesVerify(w http.ResponseWriter, r *http.Request) {
	if !wgGuard(w, r) {
		return
	}
	var req struct{ ID, Nonce, Lexicon string }
	if !readJSON(w, r, &req) {
		return
	}
	expS, _, _ := strings.Cut(req.Nonce, ".")
	exp, err := strconv.ParseInt(expS, 10, 64)
	if !validWGID(req.ID) || err != nil || len(req.Nonce) > 40 {
		writeJSON(w, 400, map[string]string{"error": "Start again"})
		return
	}
	if time.Now().Unix() > exp {
		writeJSON(w, 410, map[string]string{"error": "That code has expired — start again for a new one"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	p, about, err := wg.fetch(ctx, req.ID)
	if err != nil {
		wgError(w, err, "That woogles.io account is gone")
		return
	}
	wg.store(p)
	code := wg.verifyCode(req.ID, req.Nonce)
	if !strings.Contains(strings.ToLower(about), code) {
		stats.WGCodeMissing.Add(1)
		writeJSON(w, 409, map[string]string{"error": fmt.Sprintf("%s isn't in %s's Player bio yet. Paste it there on woogles.io (Settings → Personal info), press Save, then try again.", code, p.Username)})
		return
	}
	slog.Info("woogles account linked")
	stats.WGLinks.Add(1)
	writeJSON(w, 200, map[string]any{"token": wg.linkToken(req.ID), "id": p.ID, "username": p.Username, "card": p.view(wgLexicon(req.Lexicon))})
}

// POST /api/woogles/me {token, lexicon}: the linked account's card, for the phone's settings.
func handleWooglesMe(w http.ResponseWriter, r *http.Request) {
	if !wgGuard(w, r) {
		return
	}
	var req struct{ Token, Lexicon string }
	if !readJSON(w, r, &req) {
		return
	}
	id := wg.linkID(req.Token)
	if id == "" {
		writeJSON(w, 401, map[string]string{"error": "This phone's link has expired — link your account again"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	p, err := wg.ensure(ctx, id)
	if err != nil {
		wgError(w, err, "That woogles.io account is gone")
		return
	}
	writeJSON(w, 200, map[string]any{"id": p.ID, "username": p.Username, "card": p.view(wgLexicon(req.Lexicon)),
		"record": recordView(&WooglesLink{ID: p.ID}, true)})
}

// GET /api/woogles/avatar/{id}: a linked player's avatar, fetched from woogles.io's image host and kept with the
// profile. Only for profiles this server already has (it isn't a general image fetcher).
func handleWooglesAvatar(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !wg.enabled || !validWGID(id) || !avatarLimit.allow(clientIP(r)) {
		http.NotFound(w, r)
		return
	}
	wg.mu.Lock()
	e := wg.cache[id]
	var src string
	var img []byte
	var ct string
	if e != nil && e.p != nil {
		src = e.p.Avatar
		if e.avatarOf == src {
			img, ct = e.avatar, e.avatarCT
		}
	}
	wg.mu.Unlock()
	if src == "" {
		http.NotFound(w, r)
		return
	}
	if img == nil {
		var err error
		img, ct, err = fetchAvatar(r.Context(), src)
		if err != nil {
			stats.WGAvatarFails.Add(1)
			http.NotFound(w, r)
			return
		}
		wg.mu.Lock()
		if e.p != nil && e.p.Avatar == src {
			e.avatar, e.avatarCT, e.avatarOf = img, ct, src
		}
		wg.mu.Unlock()
	}
	stats.WGAvatars.Add(1)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400") // the URL changes with the avatar (?v=)
	w.Write(img)
}

// avatarHostOK: woogles.io keeps avatars on its S3 bucket (or its own domain).
func avatarHostOK(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	return u.Scheme == "https" && (h == "woogles-prod-assets.s3.amazonaws.com" || h == "woogles.io" || strings.HasSuffix(h, ".woogles.io"))
}

func fetchAvatar(ctx context.Context, src string) ([]byte, string, error) {
	u, err := url.Parse(src)
	if err != nil || !avatarHostOK(u) {
		return nil, "", errors.New("avatar host")
	}
	if !wg.out.allow() {
		return nil, "", errWGBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", wgUserAgent)
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if resp.StatusCode != 200 || !(ct == "image/png" || ct == "image/jpeg" || ct == "image/gif" || ct == "image/webp") {
		return nil, "", errors.New("avatar response")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, wgMaxAvatar+1))
	if err != nil || len(b) > wgMaxAvatar {
		return nil, "", errors.New("avatar size")
	}
	return b, ct, nil
}
