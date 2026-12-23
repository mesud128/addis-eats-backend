package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/mesud128/addis-eats-backend/internal/user"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/time/rate"
)

type loginRequest struct {
	Phone    string `json:"phone" example:"0911223344"`
	Password string `json:"password" example:"Customer123!"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token" example:"a1b2c3d4e5f6..."`
}

// @Summary User Login
// @Description Authenticates user credentials and returns a short-lived access token paired with a long-lived refresh token.
// @Tags auth
// @Accept json
// @Produce json
// @Param request body loginRequest true "User Credentials"
// @Success 200 {object} envelope
// @Failure 400 {object} ErrorResponse
// @Failure 401 {object} ErrorResponse
// @Router /v1/auth/login [post]
func (app *application) login(w http.ResponseWriter, r *http.Request) {
	// Login throttle: 5 attempts per minute per client key
	key := "login:" + clientKey(r)
	limiter := app.limiter.getClient(key, rate.Every(12*time.Second), 5)
	if !limiter.Allow() {
		app.rateLimitExceeded(w, r, 60)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)

	var in loginRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON payload")
		return
	}

	req := &createOrderRequest{Phone: in.Phone}
	req.Normalise()
	phone := req.Phone

	u, err := app.users.ByPhone(phone)
	if err != nil {
		// Constant-time execution defense: Compare against dummy hash if user does not exist
		_ = bcrypt.CompareHashAndPassword(user.DummyHash, []byte(in.Password))
		app.invalidCredentials(w, r)
		return
	}

	if !u.PasswordMatches(in.Password) {
		app.invalidCredentials(w, r)
		return
	}

	pair, err := app.tokens.GeneratePair(u)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": pair})
}

// @Summary Refresh Access Token
// @Description Rotates a single-use refresh token and returns a fresh access token pair.
// @Tags auth
// @Accept json
// @Produce json
// @Param request body refreshRequest true "Refresh Token Payload"
// @Success 200 {object} envelope
// @Failure 400 {object} ErrorResponse
// @Failure 401 {object} ErrorResponse
// @Router /v1/auth/refresh [post]
func (app *application) refresh(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)

	var in refreshRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.RefreshToken == "" {
		app.badRequest(w, "refresh_token is required")
		return
	}

	userID, err := app.tokens.RotateRefreshToken(in.RefreshToken)
	if err != nil {
		app.invalidCredentials(w, r)
		return
	}

	u, err := app.users.ByID(userID)
	if err != nil {
		app.invalidCredentials(w, r)
		return
	}

	pair, err := app.tokens.GeneratePair(u)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": pair})
}
