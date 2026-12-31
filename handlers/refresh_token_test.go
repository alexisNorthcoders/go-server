package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"go-server/models"
	"go-server/utils"
)

// signingKey is what utils signs with: the secret as the process started, before
// TestMain or a test sets another.
var signingKey = []byte(os.Getenv("DATABASE_SECRET"))

func withToken(handler http.HandlerFunc, method, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

// refresh trades a refresh token, and returns the access token if there is one.
func refresh(token string) (int, string) {
	w := withToken(RefreshTokenHandler, "POST", token)
	var body struct{ AccessToken string }
	json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body.AccessToken
}

// claimsOf reads a token of either kind, valid or not.
func claimsOf(t *testing.T, token string) jwt.MapClaims {
	t.Helper()
	claims := jwt.MapClaims{}
	_, _, err := jwt.NewParser().ParseUnverified(token, claims)
	assert.NoError(t, err)
	return claims
}

// withClaims signs a token again with other claims; a nil one is left out.
func withClaims(t *testing.T, token string, over map[string]any) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims(withFields(claimsOf(t, token), over))).SignedString(signingKey)
	assert.NoError(t, err)
	return signed
}

// newLogin registers a player and logs in: its id, access and refresh token.
func newLogin(t *testing.T, name string) (id, access, refreshToken string) {
	t.Helper()
	id, _ = newAccount(t, name)
	access, refreshToken, err := utils.NewLogin(name, id)
	assert.NoError(t, err)
	return id, access, refreshToken
}

func TestLoginAndRegisterGiveARefreshToken(t *testing.T) {
	freshDB(t)
	var registered, loggedIn map[string]string
	w := register("alice", "password123")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &registered))
	w = login("alice", "password123")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &loggedIn))
	assert.Equal(t, "Login successful!", loggedIn["message"])

	for _, token := range []string{registered["refreshToken"], loggedIn["refreshToken"]} {
		assert.InDelta(t, time.Now().Add(30*24*time.Hour).Unix(), claimsOf(t, token)["exp"], 5)
		status, access := refresh(token)
		assert.Equal(t, http.StatusOK, status)
		assert.Equal(t, loggedIn["userId"], claimsOf(t, access)["userId"])
	}
}

func TestRefreshGivesAnAccessTokenForAnHour(t *testing.T) {
	freshDB(t)
	id, _, token := newLogin(t, "alice")
	for range 2 { // It can be used again and again.
		status, access := refresh(token)
		assert.Equal(t, http.StatusOK, status)
		claims, err := utils.ValidateToken(access)
		assert.NoError(t, err)
		assert.Equal(t, id, claims["userId"])
		assert.Equal(t, map[string]any{"username": "alice"}, claims["user"])
		assert.InDelta(t, time.Now().Add(time.Hour).Unix(), claims["exp"], 5)
		assert.Contains(t, withToken(ValidateHandler, "POST", access).Body.String(), `"kind":"account"`)
		assert.Equal(t, http.StatusOK, withToken(MyRecordHandler, "GET", access).Code)
	}
}

func TestRefreshRefusesALoginThatIsOver(t *testing.T) {
	freshDB(t)
	_, _, token := newLogin(t, "alice")
	status, access := refresh(withClaims(t, token, map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}))
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Empty(t, access)
}

func TestRefreshTakesOnlyARefreshToken(t *testing.T) {
	freshDB(t)
	_, access, token := newLogin(t, "alice")
	guest, _ := utils.GenerateToken("anonymous", "guest-id")
	for name, bad := range map[string]string{
		"none":            "",
		"nonsense":        "nonsense",
		"access token":    access,
		"Guest's token":   guest,
		"another use":     withClaims(t, token, map[string]any{"use": "other"}),
		"no log-in":       withClaims(t, token, map[string]any{"loginId": nil}),
		"unknown Account": withClaims(t, token, map[string]any{"userId": "nobody"}),
	} {
		status, next := refresh(bad)
		assert.Equal(t, http.StatusUnauthorized, status, name)
		assert.Empty(t, next, name)
	}
}

func TestRefreshTokenIsRefusedEverywhereElse(t *testing.T) {
	freshDB(t)
	t.Setenv("BOT_RESULTS_SECRET", botSecret)
	id, _, token := newLogin(t, "alice")
	assert.Equal(t, http.StatusUnauthorized, withToken(MyRecordHandler, "GET", token).Code)
	assert.Equal(t, http.StatusUnauthorized, withToken(AppearanceHandler, "GET", token).Code)
	assert.Equal(t, http.StatusUnauthorized, withToken(AppearanceHandler, "PUT", token).Code)
	assert.Equal(t, http.StatusUnauthorized, withToken(ValidateHandler, "POST", token).Code)
	assert.Equal(t, http.StatusUnauthorized, withToken(AddScoreHandler, "POST", token).Code)
	round := roundBody([]map[string]any{roundPlayer(map[string]any{"accountId": id, "place": 1})}, nil)
	assert.Equal(t, http.StatusUnauthorized, reportRound(round, token).Code)

	// Nor does it log out.
	assert.Equal(t, http.StatusOK, withToken(LogoutHandler, "POST", token).Code)
	status, _ := refresh(token)
	assert.Equal(t, http.StatusOK, status)
}

func TestLogoutEndsTheLoginAndOnlyThat(t *testing.T) {
	freshDB(t)
	id, _, token := newLogin(t, "alice")
	_, other, err := utils.NewLogin("alice", id)
	assert.NoError(t, err)
	_, access := refresh(token)

	w := withToken(LogoutHandler, "POST", access)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"message":"Logout successful!"}`, w.Body.String())
	status, _ := refresh(token)
	assert.Equal(t, http.StatusUnauthorized, status)
	status, _ = refresh(other)
	assert.Equal(t, http.StatusOK, status, "the same Account's other log-in goes on")

	// As before, it needs no token, nor a valid one.
	for _, any := range []string{"", "nonsense", access} {
		assert.Equal(t, http.StatusOK, withToken(LogoutHandler, "POST", any).Code)
	}
	assert.Equal(t, 1, rowCount(t, "ended_logins"))
}

func TestOldLogoutsAreForgotten(t *testing.T) {
	freshDB(t)
	_, err := models.DB.Exec("INSERT INTO ended_logins (login_id, ended_at) VALUES ('old', ?)", time.Now().Add(-utils.LoginLife-time.Hour).Unix())
	assert.NoError(t, err)
	assert.NoError(t, models.EndLogin("new", utils.LoginLife))
	for id, want := range map[string]bool{"old": false, "new": true} {
		ended, err := models.LoginEnded(id)
		assert.NoError(t, err)
		assert.Equal(t, want, ended, id)
	}
}
