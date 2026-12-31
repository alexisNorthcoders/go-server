package handlers

import (
	"log"
	"net/http"

	"go-server/models"
	"go-server/utils"
)

// AchievementsHandler lists the achievements, with the logged-in Account's
// progress. Without a token, or with a Guest's, it's the bare list; a token that
// has run out is refused, so that an Account isn't told it has earned nothing.
func AchievementsHandler(w http.ResponseWriter, r *http.Request) {
	userID := ""
	if r.Header.Get("Authorization") != "" {
		var err error
		if userID, err = utils.GetUserIDFromToken(r); err != nil {
			http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
			return
		}
	}
	list, err := models.GetAchievements(userID)
	if err != nil {
		log.Printf("GetAchievements failed: %v", err)
		http.Error(w, "Failed to get achievements", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
