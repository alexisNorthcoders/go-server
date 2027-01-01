package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"go-server/models"
	"go-server/utils"
)

const (
	maxRoundBodyBytes = 16 << 10
	maxRoundPlayers   = 16
)

// roundDeaths are the ways out of a round: the engine's causes of death, and
// leaving it. Empty means alive at the end.
var roundDeaths = map[string]bool{"": true, "self": true, "body": true, "head-on": true, "starved": true, "wall": true, "left": true}

type roundPlayerRequest struct {
	// At most one of the two: a player with neither is a Guest.
	AccountID string `json:"accountId"`
	BotID     string `json:"botId"`
	Result    string `json:"result"`
	Place     int    `json:"place"`
	Score     *int   `json:"score"`
	Length    int    `json:"length"`
	Food      *int   `json:"food"`
	Death     string `json:"death"`
}

type roundRequest struct {
	RoundID   string    `json:"roundId"`
	StartedAt time.Time `json:"startedAt"`
	Mode      string    `json:"mode"`
	Speed     int       `json:"speed"`
	Kind      string    `json:"kind"`
	// A campaign round's, and no other's.
	Game  string `json:"game"`
	Stars *int   `json:"stars"`

	DurationMs *int64               `json:"durationMs"`
	Players    []roundPlayerRequest `json:"players"`
}

// toModel returns the round to store, or a message naming the first rule that
// failed.
func (req roundRequest) toModel() (models.Round, string) {
	if req.RoundID == "" || len(req.RoundID) > 100 {
		return models.Round{}, "Invalid roundId"
	}
	if req.StartedAt.IsZero() {
		return models.Round{}, "Invalid startedAt"
	}
	mode, ok := models.ParseMode(req.Mode)
	if !ok {
		return models.Round{}, "Invalid mode: must be timed or endless"
	}
	if req.Speed < 1 || req.Speed > 100 {
		return models.Round{}, "Invalid speed"
	}
	kind, ok := models.ParseRoundKind(req.Kind)
	if !ok {
		return models.Round{}, "Invalid kind: must be public, bot, ranked or campaign"
	}
	stars := 0
	if kind == models.RoundCampaign {
		if !models.ValidGameID(req.Game) || req.Stars == nil || *req.Stars < 0 || *req.Stars > models.MaxStars {
			return models.Round{}, "Invalid game or stars"
		}
		stars = *req.Stars
	} else if req.Game != "" || req.Stars != nil {
		return models.Round{}, "Only a campaign round has a game and stars"
	}
	if req.DurationMs == nil || *req.DurationMs < 0 {
		return models.Round{}, "Invalid durationMs"
	}
	if len(req.Players) == 0 || len(req.Players) > maxRoundPlayers {
		return models.Round{}, "Invalid players"
	}

	round := models.Round{
		ID: req.RoundID, StartedAt: req.StartedAt, Mode: mode, Speed: req.Speed, Kind: kind, DurationMs: *req.DurationMs,
		Game: req.Game, Stars: stars,
	}
	accounts := map[string]bool{}
	for _, p := range req.Players {
		if p.AccountID != "" && p.BotID != "" || p.BotID != "" && !models.ValidBotID(p.BotID) {
			return models.Round{}, "Invalid player: an accountId, a botId or neither"
		}
		if accounts[p.AccountID] {
			return models.Round{}, "Invalid players: an Account can play a round only once"
		}
		if p.AccountID != "" {
			accounts[p.AccountID] = true
		}
		result, ok := models.ParseOutcome(p.Result)
		if !ok {
			return models.Round{}, "Invalid result: must be win, loss or draw"
		}
		if p.Place < 1 || p.Place > len(req.Players) {
			return models.Round{}, "Invalid place"
		}
		// A score can be below 0: that is how a snake starves.
		if p.Score == nil || p.Length < 1 || p.Food == nil || *p.Food < 0 {
			return models.Round{}, "Invalid score, length or food"
		}
		if !roundDeaths[p.Death] {
			return models.Round{}, "Invalid death"
		}
		round.Players = append(round.Players, models.RoundPlayer{
			AccountID: p.AccountID, BotID: p.BotID, Result: result, Place: p.Place,
			Score: *p.Score, Length: p.Length, Food: *p.Food, Death: p.Death,
		})
	}
	if len(accounts) == 0 {
		return models.Round{}, "Invalid players: no Account among them"
	}
	if kind == models.RoundCampaign && len(accounts) > 1 {
		return models.Round{}, "Invalid players: a campaign round is one Account's"
	}
	return round, ""
}

// PostRoundHandler stores a finished round. Only the game server may send one.
func PostRoundHandler(w http.ResponseWriter, r *http.Request) {
	if !botResultsAuthorized(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	var req roundRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxRoundBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	round, problem := req.toModel()
	if problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}

	err := models.AddRound(round)
	if errors.Is(err, models.ErrUnknownAccount) {
		// Not a 404: the game server takes that for a go-server without /rounds.
		http.Error(w, "Unknown account", http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Printf("AddRound failed: %v", err)
		http.Error(w, "Failed to record round", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Round recorded"})
}

// MyRecordHandler returns what the logged-in Account has played.
func MyRecordHandler(w http.ResponseWriter, r *http.Request) {
	userID, err := utils.GetUserIDFromToken(r)
	if err != nil {
		http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
		return
	}
	record, err := models.GetAccountRecord(userID)
	if errors.Is(err, models.ErrUnknownAccount) {
		http.Error(w, "Only Accounts have a record", http.StatusForbidden)
		return
	}
	if err != nil {
		log.Printf("GetAccountRecord failed: %v", err)
		http.Error(w, "Failed to get record", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, record)
}
