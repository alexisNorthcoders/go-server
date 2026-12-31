package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go-server/models"
	"go-server/utils"
)

func getAchievements(t *testing.T, token string) map[string]models.AchievementState {
	t.Helper()
	r := httptest.NewRequest("GET", "/achievements", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	AchievementsHandler(w, r)
	assert.Equal(t, http.StatusOK, w.Code)
	var list []models.AchievementState
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	byID := map[string]models.AchievementState{}
	for _, a := range list {
		byID[a.ID] = a
	}
	assert.Len(t, byID, len(models.Achievements))
	return byID
}

func earned(all map[string]models.AchievementState) []string {
	ids := []string{}
	for _, a := range models.Achievements {
		if all[a.ID].EarnedAt != nil {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

// roundsOf reports rounds for one Account, a minute apart.
type roundsOf struct {
	t       *testing.T
	account string
	n       int
}

func (r *roundsOf) play(kind string, me map[string]any, others ...map[string]any) map[string]any {
	r.t.Helper()
	r.n++
	me["accountId"] = r.account
	body := roundBody(append([]map[string]any{roundPlayer(me)}, others...), map[string]any{
		"roundId": fmt.Sprintf("%s:%d", r.account, r.n), "kind": kind,
		"startedAt": time.Date(2026, 12, 31, 10, r.n, 0, 0, time.UTC).Format(time.RFC3339),
	})
	assert.Equal(r.t, http.StatusOK, reportRound(body, botSecret).Code)
	return body
}

func aBot(id string) map[string]any { return roundPlayer(map[string]any{"botId": id}) }

func startAchievements(t *testing.T) (*roundsOf, string) {
	t.Helper()
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	id, token := newAccount(t, "alice")
	return &roundsOf{t: t, account: id}, token
}

func TestAchievementIsGrantedOnceWithTheTimeOfItsRound(t *testing.T) {
	alice, token := startAchievements(t)
	assert.Empty(t, earned(getAchievements(t, token)))

	first := alice.play("bot", map[string]any{"result": "loss"}, aBot("rookie"))
	assert.Equal(t, http.StatusOK, reportRound(first, botSecret).Code)
	alice.play("bot", map[string]any{"result": "loss"}, aBot("rookie"))

	all := getAchievements(t, token)
	assert.Equal(t, []string{"first-round"}, earned(all))
	assert.Equal(t, 1, rowCount(t, "account_achievements"))
	// Started at 10:01, and lasted 42 seconds.
	assert.Equal(t, "2026-12-31T10:01:42Z", all["first-round"].EarnedAt.Format(time.RFC3339))
	assert.Equal(t, 1, all["first-round"].Progress)
	assert.Equal(t, 2, all["rounds-10"].Progress)
	assert.Equal(t, 10, all["rounds-10"].Goal)
}

func TestRoundCountsForEveryAccountInIt(t *testing.T) {
	alice, aliceToken := startAchievements(t)
	bob, bobToken := newAccount(t, "bob")
	_, carolToken := newAccount(t, "carol")
	alice.play("ranked", map[string]any{"result": "win"}, roundPlayer(map[string]any{"accountId": bob}))
	assert.Equal(t, []string{"first-round", "ranked-win"}, earned(getAchievements(t, aliceToken)))
	assert.Equal(t, []string{"first-round"}, earned(getAchievements(t, bobToken)))
	assert.Empty(t, earned(getAchievements(t, carolToken)))
}

func TestRoundAloneCountsForNothing(t *testing.T) {
	alice, token := startAchievements(t)
	for range 3 {
		alice.play("ranked", map[string]any{"result": "win", "place": 1, "length": 50, "food": 1000})
	}
	for id, a := range getAchievements(t, token) {
		assert.Zero(t, a.Progress, id)
		assert.Nil(t, a.EarnedAt, id)
	}
}

func TestLeavingIsALossAndNotARoundPlayed(t *testing.T) {
	alice, token := startAchievements(t)
	alice.play("bot", map[string]any{"result": "win"}, aBot("rookie"))
	alice.play("bot", map[string]any{"result": "win"}, aBot("rookie"))
	assert.Equal(t, 2, getAchievements(t, token)["win-streak-3"].Progress)
	alice.play("bot", map[string]any{"death": "left", "length": 60, "food": 59}, aBot("rookie"))
	all := getAchievements(t, token)
	assert.Equal(t, 0, all["win-streak-3"].Progress)
	assert.Equal(t, 2, all["rounds-10"].Progress)
	assert.Equal(t, 4, all["long-40"].Progress)
	assert.Equal(t, 6, all["food-1000"].Progress)
}

func TestWinStreakIsInTheOrderPlayedAndBrokenByADraw(t *testing.T) {
	alice, token := startAchievements(t)
	for _, result := range []string{"win", "win", "draw", "win", "win"} {
		alice.play("bot", map[string]any{"result": result}, aBot("rookie"))
	}
	all := getAchievements(t, token)
	assert.Nil(t, all["win-streak-3"].EarnedAt)
	assert.Equal(t, 2, all["win-streak-3"].Progress)

	// A late report of a loss before the streak doesn't break it.
	late := roundBody([]map[string]any{roundPlayer(map[string]any{"accountId": alice.account}), aBot("rookie")},
		map[string]any{"roundId": "late", "startedAt": "2026-12-31T09:00:00Z"})
	assert.Equal(t, http.StatusOK, reportRound(late, botSecret).Code)
	assert.Equal(t, 2, getAchievements(t, token)["win-streak-3"].Progress)

	alice.play("bot", map[string]any{"result": "win"}, aBot("rookie"))
	alice.play("bot", map[string]any{"result": "loss"}, aBot("rookie"))
	all = getAchievements(t, token)
	assert.NotNil(t, all["win-streak-3"].EarnedAt)
	assert.Equal(t, 3, all["win-streak-3"].Progress, "an earned one stays full")
}

func TestBeatingEachBotAndAllOfThem(t *testing.T) {
	alice, token := startAchievements(t)
	alice.play("bot", map[string]any{"result": "loss"}, aBot("munch-max"))
	alice.play("bot", map[string]any{"result": "draw"}, aBot("munch-max"))
	assert.Nil(t, getAchievements(t, token)["beat-munch-max"].EarnedAt)

	bots := []string{"rookie", "dummy", "greedy-gus", "munch-max", "gobble-goliath"}
	for i, bot := range bots {
		all := getAchievements(t, token)
		assert.Equal(t, i, all["beat-all"].Progress)
		assert.Nil(t, all["beat-all"].EarnedAt)
		// Any kind of round with the bot in it will do, and other players in it too.
		alice.play([]string{"bot", "public", "ranked"}[i%3], map[string]any{"result": "win"}, aBot(bot), roundPlayer(map[string]any{"place": 3}))
		assert.NotNil(t, getAchievements(t, token)["beat-"+bot].EarnedAt, bot)
	}
	assert.NotNil(t, getAchievements(t, token)["beat-all"].EarnedAt)
}

func TestLengthFoodAndRoundsAddUp(t *testing.T) {
	alice, token := startAchievements(t)
	for i := range 10 {
		assert.Equal(t, i, getAchievements(t, token)["rounds-10"].Progress)
		alice.play("bot", map[string]any{"length": 30 + i, "food": 100}, aBot("rookie"))
	}
	all := getAchievements(t, token)
	assert.Equal(t, []string{"first-round", "rounds-10", "food-1000"}, earned(all))
	assert.Equal(t, 39, all["long-40"].Progress)
	alice.play("bot", map[string]any{"length": 40}, aBot("rookie"))
	assert.NotNil(t, getAchievements(t, token)["long-40"].EarnedAt)
}

func TestRoundsStoredBeforeAchievementsAreGrantedAtStart(t *testing.T) {
	alice, token := startAchievements(t)
	alice.play("bot", map[string]any{"result": "win"}, aBot("dummy"))
	alice.play("bot", map[string]any{"result": "loss"}, aBot("dummy"))
	before := getAchievements(t, token)
	_, err := models.DB.Exec("DROP TABLE account_achievements")
	assert.NoError(t, err)

	for range 2 {
		models.DB.Close()
		assert.NoError(t, models.InitDB())
		assert.Equal(t, before, getAchievements(t, token))
	}
	assert.Equal(t, []string{"first-round", "beat-dummy"}, earned(before))
	assert.Equal(t, 2, rowCount(t, "account_achievements"))
}

func TestAchievementsWithoutAnAccount(t *testing.T) {
	startAchievements(t)
	guest, _ := utils.GenerateToken("anonymous", "guest-id")
	for _, token := range []string{"", guest} {
		for id, a := range getAchievements(t, token) {
			assert.Zero(t, a.Progress, id)
			assert.Nil(t, a.EarnedAt, id)
		}
	}
	r := httptest.NewRequest("GET", "/achievements", nil)
	r.Header.Set("Authorization", "Bearer nonsense")
	w := httptest.NewRecorder()
	AchievementsHandler(w, r)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestAchievementIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range models.Achievements {
		assert.False(t, seen[a.ID], a.ID)
		assert.Positive(t, a.Goal, a.ID)
		seen[a.ID] = true
	}
}
