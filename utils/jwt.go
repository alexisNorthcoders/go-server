package utils

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// An access token lasts tokenLife. The refresh token given with it at log-in gets
// more of them until the log-in is LoginLife old.
const (
	tokenLife = time.Hour
	LoginLife = 30 * 24 * time.Hour
)

// refreshUse is what a refresh token's "use" claim says. An access token has no
// such claim, so that neither is ever taken for the other.
const refreshUse = "refresh"

var errWrongUse = errors.New("not a token for this")

var secretKey = []byte(os.Getenv("DATABASE_SECRET"))

func sign(username, userID, loginID, use string, expires time.Time) (string, error) {
	claims := jwt.MapClaims{
		"user":   map[string]string{"username": username},
		"userId": userID,
		"exp":    expires.Unix(),
	}
	if loginID != "" {
		claims["loginId"] = loginID
	}
	if use != "" {
		claims["use"] = use
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secretKey)
}

// GenerateToken makes an access token that belongs to no log-in, as a Guest's.
func GenerateToken(username, userID string) (string, error) {
	return sign(username, userID, "", "", time.Now().Add(tokenLife))
}

// NewLogin starts a log-in: its first access token, and its refresh token.
func NewLogin(username, userID string) (access, refresh string, err error) {
	loginID, now := uuid.New().String(), time.Now()
	if access, err = sign(username, userID, loginID, "", now.Add(tokenLife)); err != nil {
		return "", "", err
	}
	refresh, err = sign(username, userID, loginID, refreshUse, now.Add(LoginLife))
	return access, refresh, err
}

// NextToken makes a new access token for the log-in of a refresh token's claims.
func NextToken(refresh jwt.MapClaims) (string, error) {
	user, _ := refresh["user"].(map[string]any)
	username, _ := user["username"].(string)
	userID, _ := refresh["userId"].(string)
	return sign(username, userID, LoginID(refresh), "", time.Now().Add(tokenLife))
}

// LoginID names the log-in a token belongs to, "" for one that has none.
func LoginID(claims jwt.MapClaims) string {
	id, _ := claims["loginId"].(string)
	return id
}

// ValidateToken returns the claims of a valid access token. A refresh token is
// refused.
func ValidateToken(tokenStr string) (jwt.MapClaims, error) {
	claims, err := parse(tokenStr)
	if err != nil {
		return nil, err
	}
	if _, ok := claims["use"]; ok {
		return nil, errWrongUse
	}
	return claims, nil
}

// ValidateRefreshToken returns the claims of a valid refresh token. Any other
// token is refused.
func ValidateRefreshToken(tokenStr string) (jwt.MapClaims, error) {
	claims, err := parse(tokenStr)
	if err != nil {
		return nil, err
	}
	if claims["use"] != refreshUse || LoginID(claims) == "" {
		return nil, errWrongUse
	}
	return claims, nil
}

func parse(tokenStr string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenStr, func(token *jwt.Token) (interface{}, error) {
		return secretKey, nil
	})
	if err != nil {
		return nil, err
	}
	return token.Claims.(jwt.MapClaims), nil
}

func GetUserIDFromToken(r *http.Request) (string, error) {
	authHeader := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return "", errors.New("missing auth header")
	}
	token := strings.TrimPrefix(authHeader, "Bearer ")

	claims, err := ValidateToken(token)
	if err != nil {
		return "", err
	}

	userID, ok := claims["userId"].(string)
	if !ok {
		return "", errors.New("userId claim not found")
	}
	return userID, nil
}
