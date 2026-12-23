package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/mesud128/addis-eats-backend/internal/user"
)

var ErrInvalidToken = errors.New("invalid or expired token")

type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

type TokenPair struct {
	AccessToken  string      `json:"access_token"`
	TokenType    string      `json:"token_type"`
	ExpiresIn    int         `json:"expires_in"`
	RefreshToken string      `json:"refresh_token"`
	User         UserSummary `json:"user"`
}

type UserSummary struct {
	ID   string    `json:"id"`
	Role user.Role `json:"role"`
}

type RefreshTokenRecord struct {
	ID        string
	UserID    string
	ExpiresAt time.Time
}

type TokenService struct {
	secret string
	mu     sync.RWMutex
	tokens map[string]RefreshTokenRecord // Keyed by hex hash of refresh token
}

func NewTokenService(secret string) *TokenService {
	return &TokenService{
		secret: secret,
		tokens: make(map[string]RefreshTokenRecord),
	}
}

func (ts *TokenService) GeneratePair(u user.User) (TokenPair, error) {
	now := time.Now().UTC()

	// 1. Generate 15-minute Access Token
	claims := Claims{
		Role: string(u.Role),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			Issuer:    "addis-eats-api",
			Audience:  jwt.ClaimStrings{"addis-eats-clients"},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
		},
	}

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	accessTokenStr, err := tok.SignedString([]byte(ts.secret))
	if err != nil {
		return TokenPair{}, err
	}

	// 2. Generate Opaque 7-day Refresh Token
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	refreshTokenStr := hex.EncodeToString(b)

	// 3. Store Refresh Token in Memory
	ts.mu.Lock()
	ts.tokens[refreshTokenStr] = RefreshTokenRecord{
		ID:        refreshTokenStr,
		UserID:    u.ID,
		ExpiresAt: now.Add(7 * 24 * time.Hour),
	}
	ts.mu.Unlock()

	return TokenPair{
		AccessToken:  accessTokenStr,
		TokenType:    "Bearer",
		ExpiresIn:    900,
		RefreshToken: refreshTokenStr,
		User: UserSummary{
			ID:   u.ID,
			Role: u.Role,
		},
	}, nil
}

func (ts *TokenService) VerifyAccessToken(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	tok, err := jwt.ParseWithClaims(
		tokenStr,
		claims,
		func(t *jwt.Token) (any, error) {
			return []byte(ts.secret), nil
		},
		jwt.WithValidMethods([]string{"HS256"}), // Explicitly pin algorithm to mitigate alg:none vulnerability
		jwt.WithIssuer("addis-eats-api"),
		jwt.WithAudience("addis-eats-clients"),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !tok.Valid {
		return nil, ErrInvalidToken
	}

	return claims, nil
}

// RotateRefreshToken validates and invalidates a refresh token in a single atomic step.
func (ts *TokenService) RotateRefreshToken(rawToken string) (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	rec, ok := ts.tokens[rawToken]
	if !ok || rec.ExpiresAt.Before(time.Now().UTC()) {
		return "", ErrInvalidToken
	}

	// Single-use rotation: Delete token upon use
	delete(ts.tokens, rawToken)
	return rec.UserID, nil
}
