package utils

import (
	"errors"
	"maps"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// A token lasts tokenLife. It can be swapped for a new one until its log-in is
// LoginLife old.
const (
	tokenLife = time.Hour
	LoginLife = 30 * 24 * time.Hour
)

// ErrLoginTooOld is for a token whose log-in is too long ago to go on, or that
// doesn't say when it was (one from before tokens could be swapped).
var ErrLoginTooOld = errors.New("log-in too old")

var secretKey = []byte(os.Getenv("DATABASE_SECRET"))

// GenerateToken makes the first token of a new log-in.
func GenerateToken(username, userID string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"user":   map[string]string{"username": username},
		"userId": userID,
		"exp":    now.Add(tokenLife).Unix(),
		// The same in every token this one is swapped for.
		"loginId": uuid.New().String(),
		"loginAt": now.Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(secretKey)
}

// RefreshToken makes the next token of a log-in, from the claims of one that is
// still valid. It returns ErrLoginTooOld LoginLife after the log-in.
func RefreshToken(claims jwt.MapClaims) (string, error) {
	loginAt, ok := claims["loginAt"].(float64)
	if !ok || LoginID(claims) == "" || time.Since(time.Unix(int64(loginAt), 0)) > LoginLife {
		return "", ErrLoginTooOld
	}
	next := maps.Clone(claims)
	next["exp"] = time.Now().Add(tokenLife).Unix()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, next).SignedString(secretKey)
}

// LoginID names the log-in a token belongs to, "" for a token from before they
// had names.
func LoginID(claims jwt.MapClaims) string {
	id, _ := claims["loginId"].(string)
	return id
}

func ValidateToken(tokenStr string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenStr, func(token *jwt.Token) (interface{}, error) {
		return secretKey, nil
	})
	if err != nil || !token.Valid {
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
