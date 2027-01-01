package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"go-server/models"
	"go-server/utils"
)

// newAccount registers a player and returns its id and token.
func newAccount(t *testing.T, name string) (string, string) {
	t.Helper()
	assert.NoError(t, models.CreateUser(name, "hash"))
	user, err := models.FindByUsername(name)
	assert.NoError(t, err)
	token, err := utils.GenerateToken(name, user.ID)
	assert.NoError(t, err)
	return user.ID, token
}

func withFields(body, over map[string]any) map[string]any {
	for k, v := range over {
		if v == nil {
			delete(body, k)
		} else {
			body[k] = v
		}
	}
	return body
}

func roundPlayer(over map[string]any) map[string]any {
	return withFields(map[string]any{"result": "loss", "place": 2, "score": 10, "length": 4, "food": 3, "death": "self"}, over)
}

func roundBody(players []map[string]any, over map[string]any) map[string]any {
	return withFields(map[string]any{
		"roundId": "room1:1", "startedAt": "2026-12-31T10:00:00.123Z", "mode": "timed", "speed": 8,
		"kind": "bot", "durationMs": 42000, "players": players,
	}, over)
}

func reportRound(body map[string]any, token string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	PostRoundHandler(w, postJSON("/rounds", body, token))
	return w
}

func myRecord(token string) (*httptest.ResponseRecorder, models.AccountRecord) {
	r := httptest.NewRequest("GET", "/my-record", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	MyRecordHandler(w, r)
	var rec models.AccountRecord
	json.Unmarshal(w.Body.Bytes(), &rec)
	return w, rec
}

func rowCount(t *testing.T, table string) int {
	t.Helper()
	var n int
	assert.NoError(t, models.DB.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&n))
	return n
}

func TestRoundTakesEveryWayToDie(t *testing.T) {
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	id, _ := newAccount(t, "alice")
	for death, status := range map[string]int{
		"self": 200, "body": 200, "head-on": 200, "starved": 200, "wall": 200, "left": 200, "bored": 400,
	} {
		body := roundBody([]map[string]any{roundPlayer(map[string]any{"accountId": id, "place": 1, "death": death})}, map[string]any{"roundId": death})
		assert.Equal(t, status, reportRound(body, botSecret).Code, death)
	}
	var stored int
	assert.NoError(t, models.DB.QueryRow("SELECT COUNT(*) FROM round_players WHERE death = 'wall'").Scan(&stored))
	assert.Equal(t, 1, stored)
}

func TestRoundIsStoredWithEverythingAndOnlyOnce(t *testing.T) {
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	id, _ := newAccount(t, "alice")
	body := roundBody([]map[string]any{
		roundPlayer(map[string]any{"accountId": id}),
		roundPlayer(map[string]any{"botId": "rookie", "result": "win", "place": 1, "score": 25, "death": nil}),
		roundPlayer(map[string]any{"place": 3, "score": -1, "death": "starved"}),
	}, nil)

	assert.Equal(t, http.StatusOK, reportRound(body, botSecret).Code)
	assert.Equal(t, http.StatusOK, reportRound(body, botSecret).Code)
	assert.Equal(t, 1, rowCount(t, "rounds"))
	assert.Equal(t, 3, rowCount(t, "round_players"))

	var startedAt, mode, kind string
	var speed, duration int
	assert.NoError(t, models.DB.QueryRow("SELECT strftime('%Y-%m-%d %H:%M', started_at), mode, speed, kind, duration_ms FROM rounds").
		Scan(&startedAt, &mode, &speed, &kind, &duration))
	assert.Equal(t, []any{"2026-12-31 10:00", "timed", 8, "bot", 42000}, []any{startedAt, mode, speed, kind, duration})

	var result, death string
	var place, score, length, food int
	assert.NoError(t, models.DB.QueryRow("SELECT result, place, score, length, food, death FROM round_players WHERE user_id = ?", id).
		Scan(&result, &place, &score, &length, &food, &death))
	assert.Equal(t, []any{"loss", 2, 10, 4, 3, "self"}, []any{result, place, score, length, food, death})

	var guests, alive int
	assert.NoError(t, models.DB.QueryRow("SELECT COUNT(*) FROM round_players WHERE user_id IS NULL AND bot_id IS NULL").Scan(&guests))
	assert.NoError(t, models.DB.QueryRow("SELECT COUNT(*) FROM round_players WHERE death IS NULL").Scan(&alive))
	assert.Equal(t, 1, guests)
	assert.Equal(t, 1, alive)
}

func TestRoundRefusedWithoutValidSecret(t *testing.T) {
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	id, token := newAccount(t, "alice")
	body := roundBody([]map[string]any{roundPlayer(map[string]any{"accountId": id})}, nil)
	for _, bad := range []string{"", "wrong", token} {
		assert.Equal(t, http.StatusUnauthorized, reportRound(body, bad).Code)
	}
	t.Setenv("BOT_RESULTS_SECRET", "")
	assert.Equal(t, http.StatusUnauthorized, reportRound(body, "").Code)
	assert.Equal(t, 0, rowCount(t, "rounds"))
}

func TestBadRoundIsRefused(t *testing.T) {
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	id, _ := newAccount(t, "alice")

	for name, over := range map[string]map[string]any{
		"missing roundId":    {"roundId": nil},
		"missing startedAt":  {"startedAt": nil},
		"bad startedAt":      {"startedAt": "yesterday"},
		"bad mode":           {"mode": "vs-bot"},
		"missing speed":      {"speed": nil},
		"bad kind":           {"kind": "exhibition"},
		"missing durationMs": {"durationMs": nil},
		"negative duration":  {"durationMs": -1},
		"no players":         {"players": []map[string]any{}},
	} {
		body := roundBody([]map[string]any{roundPlayer(map[string]any{"accountId": id, "place": 1})}, over)
		assert.Equal(t, http.StatusBadRequest, reportRound(body, botSecret).Code, name)
	}

	for name, over := range map[string]map[string]any{
		"account and bot": {"botId": "rookie"},
		"bad result":      {"result": "won"},
		"place 0":         {"place": 0},
		"place too high":  {"place": 3},
		"missing score":   {"score": nil},
		"missing length":  {"length": nil},
		"missing food":    {"food": nil},
		"bad death":       {"death": "bored"},
		"unknown account": {"accountId": "nobody"},
		"only a Guest":    {"accountId": nil},
	} {
		me := withFields(roundPlayer(map[string]any{"accountId": id}), over)
		body := roundBody([]map[string]any{me, roundPlayer(map[string]any{"botId": "rookie"})}, nil)
		assert.Equal(t, http.StatusBadRequest, reportRound(body, botSecret).Code, name)
	}

	twice := roundBody([]map[string]any{roundPlayer(map[string]any{"accountId": id}), roundPlayer(map[string]any{"accountId": id})}, nil)
	assert.Equal(t, http.StatusBadRequest, reportRound(twice, botSecret).Code)
	assert.Equal(t, 0, rowCount(t, "rounds"))
	assert.Equal(t, 0, rowCount(t, "round_players"))
}

func TestMyRecordTotalsAndPerBot(t *testing.T) {
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	alice, aliceToken := newAccount(t, "alice")
	bob, bobToken := newAccount(t, "bob")

	w, rec := myRecord(aliceToken)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"played":0,"won":0,"lost":0,"drawn":0,"bestScore":0,"longestSnake":0,"bots":{}}`, w.Body.String())

	send := func(id string, kind string, players ...map[string]any) {
		t.Helper()
		assert.Equal(t, http.StatusOK, reportRound(roundBody(players, map[string]any{"roundId": id, "kind": kind}), botSecret).Code)
	}
	me := func(result string, score, length int) map[string]any {
		return roundPlayer(map[string]any{"accountId": alice, "result": result, "score": score, "length": length})
	}
	bot := func(id string) map[string]any { return roundPlayer(map[string]any{"botId": id, "place": 1}) }
	send("r1", "bot", me("win", 30, 5), bot("rookie"))
	send("r2", "public", me("loss", 90, 3), bot("rookie"))
	send("r3", "ranked", me("draw", 10, 12), bot("munch-max"))
	send("r4", "public", me("win", 20, 4), roundPlayer(map[string]any{"accountId": bob, "score": -2, "length": 1}))

	_, rec = myRecord(aliceToken)
	assert.Equal(t, models.AccountRecord{
		Tally: models.Tally{Played: 4, Won: 2, Lost: 1, Drawn: 1}, BestScore: 90, LongestSnake: 12,
		Bots: map[string]models.Tally{"rookie": {Played: 2, Won: 1, Lost: 1}, "munch-max": {Played: 1, Drawn: 1}},
	}, rec)

	_, rec = myRecord(bobToken)
	assert.Equal(t, models.AccountRecord{
		Tally: models.Tally{Played: 1, Lost: 1}, LongestSnake: 1, Bots: map[string]models.Tally{},
	}, rec)
}

func TestMyRecordNeedsAnAccount(t *testing.T) {
	freshDB(t)
	guest, _ := utils.GenerateToken("anonymous", "guest-id")
	for token, status := range map[string]int{"": http.StatusUnauthorized, "nonsense": http.StatusUnauthorized, guest: http.StatusForbidden} {
		w, _ := myRecord(token)
		assert.Equal(t, status, w.Code)
	}
}
