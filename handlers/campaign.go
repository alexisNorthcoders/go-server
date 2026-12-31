package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"go-server/models"
	"go-server/utils"
)

const maxClaimBodyBytes = 4 << 10

// campaignAccount returns the logged-in Account's id. Without one it has
// answered the request, and returns false.
func campaignAccount(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID, err := utils.GetUserIDFromToken(r)
	if err != nil {
		http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
		return "", false
	}
	ok, err := models.IsAccount(userID)
	if err != nil {
		log.Printf("IsAccount failed: %v", err)
		http.Error(w, "Failed to check the account", http.StatusInternalServerError)
		return "", false
	}
	if !ok {
		http.Error(w, "Only Accounts have campaign progress", http.StatusForbidden)
		return "", false
	}
	return userID, true
}

func writeCampaignProgress(w http.ResponseWriter, userID string) {
	games, err := models.GetCampaignProgress(userID)
	if errors.Is(err, models.ErrUnknownAccount) {
		http.Error(w, "Only Accounts have campaign progress", http.StatusForbidden)
		return
	}
	if err != nil {
		log.Printf("GetCampaignProgress failed: %v", err)
		http.Error(w, "Failed to get campaign progress", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": games})
}

// CampaignProgressHandler returns the logged-in Account's best stars per game.
func CampaignProgressHandler(w http.ResponseWriter, r *http.Request) {
	if userID, ok := campaignAccount(w, r); ok {
		writeCampaignProgress(w, userID)
	}
}

// ClaimCampaignProgressHandler gives the logged-in Account the stars its player
// won as a Guest, which only the client kept. It can't know that they were won,
// so they are for the first map alone, and marked as claimed. It answers with the
// progress as it is then.
func ClaimCampaignProgressHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := campaignAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Stars map[string]int `json:"stars"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxClaimBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Stars == nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	for game, stars := range req.Stars {
		if !models.OnOpeningMap(game) {
			http.Error(w, "Only the first map's stars can be claimed", http.StatusBadRequest)
			return
		}
		if stars < 0 || stars > models.MaxStars {
			http.Error(w, "Invalid stars: must be 0 to 3", http.StatusBadRequest)
			return
		}
	}
	if err := models.ClaimStars(userID, req.Stars); err != nil {
		log.Printf("ClaimStars failed: %v", err)
		http.Error(w, "Failed to claim stars", http.StatusInternalServerError)
		return
	}
	writeCampaignProgress(w, userID)
}
