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

func postWithToken(handler http.HandlerFunc, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

// refresh swaps a token, and returns the new one if there is one.
func refresh(token string) (int, string) {
	w := postWithToken(RefreshTokenHandler, token)
	var body struct{ AccessToken, UserID string }
	json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body.AccessToken
}

// withClaims signs a token again with other claims; a nil one is left out.
func withClaims(t *testing.T, token string, over map[string]any) string {
	t.Helper()
	claims, err := utils.ValidateToken(token)
	assert.NoError(t, err)
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims(withFields(claims, over))).SignedString(signingKey)
	assert.NoError(t, err)
	return signed
}

func TestRefreshGivesANewHourToTheSameLogin(t *testing.T) {
	freshDB(t)
	id, token := newAccount(t, "alice")
	// 50 minutes into its hour.
	soon := time.Now().Add(10 * time.Minute).Unix()
	status, next := refresh(withClaims(t, token, map[string]any{"exp": soon}))
	assert.Equal(t, http.StatusOK, status)

	before, _ := utils.ValidateToken(token)
	after, err := utils.ValidateToken(next)
	assert.NoError(t, err)
	assert.Equal(t, id, after["userId"])
	assert.Equal(t, before["user"], after["user"])
	assert.Equal(t, before["loginAt"], after["loginAt"], "swapping doesn't start the 30 days again")
	assert.InDelta(t, time.Now().Add(time.Hour).Unix(), after["exp"], 5)

	w := postWithToken(ValidateHandler, next)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"kind":"account"`)
	status, _ = refresh(next)
	assert.Equal(t, http.StatusOK, status)
}

func TestRefreshRefusesATokenThatRanOut(t *testing.T) {
	freshDB(t)
	_, token := newAccount(t, "alice")
	status, next := refresh(withClaims(t, token, map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}))
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Empty(t, next)
}

func TestRefreshEndsThirtyDaysAfterTheLogin(t *testing.T) {
	freshDB(t)
	_, token := newAccount(t, "alice")
	daysAgo := func(days int, more time.Duration) string {
		return withClaims(t, token, map[string]any{"loginAt": time.Now().AddDate(0, 0, -days).Add(-more).Unix()})
	}
	status, _ := refresh(daysAgo(29, 23*time.Hour))
	assert.Equal(t, http.StatusOK, status)
	status, next := refresh(daysAgo(30, time.Hour))
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Empty(t, next)
}

func TestRefreshRefusesEverythingElse(t *testing.T) {
	freshDB(t)
	_, token := newAccount(t, "alice")
	guest, _ := utils.GenerateToken("anonymous", "guest-id")
	for name, c := range map[string]struct {
		token  string
		status int
	}{
		"none":                {"", http.StatusUnauthorized},
		"nonsense":            {"nonsense", http.StatusUnauthorized},
		"Guest":               {guest, http.StatusForbidden},
		"from before loginAt": {withClaims(t, token, map[string]any{"loginAt": nil, "loginId": nil}), http.StatusUnauthorized},
		"no loginId":          {withClaims(t, token, map[string]any{"loginId": nil}), http.StatusUnauthorized},
	} {
		status, next := refresh(c.token)
		assert.Equal(t, c.status, status, name)
		assert.Empty(t, next, name)
	}
}

func TestLogoutEndsTheLoginAndOnlyThat(t *testing.T) {
	freshDB(t)
	id, token := newAccount(t, "alice")
	other, _ := utils.GenerateToken("alice", id)
	_, next := refresh(token)

	w := postWithToken(LogoutHandler, next)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"message":"Logout successful!"}`, w.Body.String())
	for _, ended := range []string{token, next} {
		status, _ := refresh(ended)
		assert.Equal(t, http.StatusUnauthorized, status)
	}
	status, _ := refresh(other)
	assert.Equal(t, http.StatusOK, status, "the same Account's other log-in goes on")

	// As before, it needs no token, nor a valid one.
	for _, any := range []string{"", "nonsense", next} {
		assert.Equal(t, http.StatusOK, postWithToken(LogoutHandler, any).Code)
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
