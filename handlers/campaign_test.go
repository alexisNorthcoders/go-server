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

func campaignProgress(t *testing.T, w *httptest.ResponseRecorder) []models.GameProgress {
	t.Helper()
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct{ Games []models.GameProgress }
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return body.Games
}

func getProgress(token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/campaign-progress", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	CampaignProgressHandler(w, r)
	return w
}

func claim(body any, token string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	ClaimCampaignProgressHandler(w, postJSON("/campaign-progress/claim", body, token))
	return w
}

func claimed(stars map[string]int) map[string]any { return map[string]any{"stars": stars} }

// startCampaign gives a function that reports one of alice's campaign games.
func startCampaign(t *testing.T) (play func(roundID, game string, stars int, others ...map[string]any), token string) {
	t.Helper()
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	id, token := newAccount(t, "alice")
	return func(roundID, game string, stars int, others ...map[string]any) {
		t.Helper()
		result := "loss"
		if stars > 0 {
			result = "win"
		}
		me := roundPlayer(map[string]any{"accountId": id, "place": 1, "result": result, "length": 50})
		body := roundBody(append([]map[string]any{me}, others...), map[string]any{"roundId": roundID, "kind": "campaign", "game": game, "stars": stars})
		assert.Equal(t, http.StatusOK, reportRound(body, botSecret).Code)
	}, token
}

func TestCampaignKeepsTheBestStars(t *testing.T) {
	play, token := startCampaign(t)
	w := getProgress(token)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"games":[]}`, w.Body.String())

	play("r1", "doormat-2", 2, aBot("dummy"))
	play("r2", "doormat-2", 0, aBot("dummy"))
	play("r3", "doormat-2", 1, aBot("dummy"))
	play("r4", "doormat-1", 1)
	play("r4", "doormat-1", 3)
	play("r5", "doormat-3", 0)
	// No list of games here: a later map's need no change.
	play("r6", "larder-1", 3)
	assert.Equal(t, []models.GameProgress{
		{Game: "doormat-1", Stars: 1}, {Game: "doormat-2", Stars: 2}, {Game: "larder-1", Stars: 3},
	}, campaignProgress(t, getProgress(token)))
	assert.Equal(t, 6, rowCount(t, "campaign_rounds"))

	_, bob := newAccount(t, "bob")
	assert.Empty(t, campaignProgress(t, getProgress(bob)))
}

func TestBadCampaignRoundIsRefused(t *testing.T) {
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	alice, _ := newAccount(t, "alice")
	bob, _ := newAccount(t, "bob")
	players := func(ids ...string) []map[string]any {
		list := []map[string]any{}
		for _, id := range ids {
			list = append(list, roundPlayer(map[string]any{"accountId": id, "place": 1}))
		}
		return list
	}
	for name, over := range map[string]map[string]any{
		"no game":              {"game": nil},
		"no slug":              {"game": "Doormat 1"},
		"no stars":             {"stars": nil},
		"four stars":           {"stars": 4},
		"stars below 0":        {"stars": -1},
		"another kind's stars": {"kind": "bot", "game": nil},
		"another kind's game":  {"kind": "bot", "stars": nil},
		"two Accounts":         {"players": players(alice, bob)},
	} {
		body := withFields(roundBody(players(alice), map[string]any{"kind": "campaign", "game": "doormat-1", "stars": 1}), over)
		assert.Equal(t, http.StatusBadRequest, reportRound(body, botSecret).Code, name)
	}
	assert.Equal(t, 0, rowCount(t, "rounds")+rowCount(t, "campaign_rounds")+rowCount(t, "campaign_stars"))
}

func TestCampaignRoundCountsOnlyAgainstABot(t *testing.T) {
	play, token := startCampaign(t)
	play("alone", "doormat-1", 3)
	for id, a := range getAchievements(t, token) {
		assert.Zero(t, a.Progress, id)
	}
	_, rec := myRecord(token)
	assert.Equal(t, models.AccountRecord{Bots: map[string]models.Tally{}}, rec)

	play("sock", "doormat-2", 1, aBot("dummy"))
	assert.Equal(t, []string{"first-round", "beat-dummy", "long-40"}, earned(getAchievements(t, token)))
	_, rec = myRecord(token)
	assert.Equal(t, models.Tally{Played: 1, Won: 1}, rec.Tally)
	assert.Equal(t, models.Tally{Played: 1, Won: 1}, rec.Bots["dummy"])
}

func TestCampaignRoundWithTheSameBotTwice(t *testing.T) {
	play, token := startCampaign(t)
	play("night-shift", "larder-6", 2, aBot("rookie"), aBot("rookie"))
	play("first-day", "doormat-6", 1, aBot("rookie"))
	_, rec := myRecord(token)
	assert.Equal(t, models.Tally{Played: 2, Won: 2}, rec.Tally)
	assert.Equal(t, map[string]models.Tally{"rookie": {Played: 2, Won: 2}}, rec.Bots, "a round counts once, however many of the bot were in it")
	assert.Equal(t, 5, rowCount(t, "round_players"))
}

func TestClaimNeverLowersAndMarksOnlyWhatItAdds(t *testing.T) {
	play, token := startCampaign(t)
	play("r1", "doormat-1", 2)
	play("r2", "doormat-2", 1, aBot("dummy"))

	want := []models.GameProgress{
		{Game: "doormat-1", Stars: 2}, {Game: "doormat-2", Stars: 3, Claimed: 2}, {Game: "doormat-3", Stars: 1, Claimed: 1},
	}
	claims := claimed(map[string]int{"doormat-1": 1, "doormat-2": 3, "doormat-3": 1, "doormat-4": 0})
	assert.Equal(t, want, campaignProgress(t, claim(claims, token)))
	assert.Equal(t, want, campaignProgress(t, claim(claims, token)), "claiming twice changes nothing")
	assert.Equal(t, want, campaignProgress(t, getProgress(token)))

	// Won for real afterwards: the stars that were claimed stay claimed, and a new one isn't.
	play("r3", "doormat-3", 2)
	assert.Contains(t, campaignProgress(t, getProgress(token)), models.GameProgress{Game: "doormat-3", Stars: 2, Claimed: 1})
}

func TestBadClaimIsRefusedWhole(t *testing.T) {
	_, token := startCampaign(t)
	for name, body := range map[string]any{
		"another map":   claimed(map[string]int{"doormat-1": 3, "larder-1": 3}),
		"the third map": claimed(map[string]int{"wigglewells-1": 1}),
		"no such game":  claimed(map[string]int{"doormat-7": 1}),
		"four stars":    claimed(map[string]int{"doormat-1": 3, "doormat-2": 4}),
		"stars below 0": claimed(map[string]int{"doormat-1": -1}),
		"no stars":      map[string]any{},
		"not a claim":   []int{1},
	} {
		assert.Equal(t, http.StatusBadRequest, claim(body, token).Code, name)
	}
	assert.Equal(t, 0, rowCount(t, "campaign_stars"))
}

func TestCampaignProgressIsForAccounts(t *testing.T) {
	freshDB(t)
	guest, _ := utils.GenerateToken("anonymous", "guest-id")
	for token, status := range map[string]int{"": http.StatusUnauthorized, "nonsense": http.StatusUnauthorized, guest: http.StatusForbidden} {
		assert.Equal(t, status, getProgress(token).Code)
		assert.Equal(t, status, claim(claimed(map[string]int{"doormat-1": 3}), token).Code)
	}
	assert.Equal(t, 0, rowCount(t, "campaign_stars"))
}
