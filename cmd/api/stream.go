package main

import (
	"context"
	"net/http"
	"time"

	"github.com/mesud128/addis-eats-backend/internal/auth"
	"github.com/mesud128/addis-eats-backend/internal/stream"
	"github.com/coder/websocket"
)

type ticketResponse struct {
	Ticket    string `json:"ticket" example:"st_7f3a9c21b4e8"`
	ExpiresIn int    `json:"expires_in" example:"30"`
}

// @Summary Request WebSocket Stream Ticket
// @Description Generates a short-lived (30s), single-use ticket for establishing WebSocket streams.
// @Tags stream
// @Produce json
// @Security bearerAuth
// @Success 200 {object} ticketResponse
// @Failure 401 {object} ErrorResponse
// @Router /v1/stream/ticket [post]
func (app *application) createStreamTicket(w http.ResponseWriter, r *http.Request) {
	claims, ok := authenticatedUserFrom(r)
	if !ok {
		app.invalidToken(w, r)
		return
	}

	ticket := app.tickets.Issue(claims.Subject)

	writeJSON(w, http.StatusOK, envelope{
		"data": ticketResponse{
			Ticket:    ticket,
			ExpiresIn: 30,
		},
	})
}

// @Summary Stream Live Order Status Changes
// @Description Opens a WebSocket connection to receive real-time order updates. Authenticated via a single-use ticket parameter.
// @Tags stream
// @Param id path string true "Order ID"
// @Param ticket query string true "Single-use stream ticket"
// @Success 101 {string} string "Switching Protocols"
// @Failure 401 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /v1/orders/{id}/stream [get]
func (app *application) streamOrderStatus(w http.ResponseWriter, r *http.Request) {
	// 1. Consume and validate single-use ticket before protocol upgrade
	ticket := r.URL.Query().Get("ticket")
	userID, ok := app.tickets.Consume(ticket)
	if !ok || ticket == "" {
		app.invalidToken(w, r)
		return
	}

	// 2. Fetch order and verify object permissions before protocol upgrade
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	o, err := app.orders.ByID(id)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	claims := &auth.Claims{Role: "customer"}
	claims.Subject = userID

	if !app.canView(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	// 3. Perform WebSocket handshake with Origin verification
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: app.config.origins,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	client := &stream.Client{
		UserID: userID,
		Send:   make(chan []byte, 16),
		Conn:   conn,
	}

	app.hub.Add(client)
	defer app.hub.Remove(client)

	done := make(chan struct{})

	// Reader Pump: Reads control frames (ping/pong) and enforces max message read limits
	go func() {
		defer close(done)
		conn.SetReadLimit(32 * 1024) // Cap frame size at 32 KB
		for {
			_, _, err := conn.Read(r.Context())
			if err != nil {
				return
			}
		}
	}()

	// Heartbeat Ticker: Transmits pings every 30 seconds to detect dead connections
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	// Writer Pump: Single writer goroutine handling message delivery and heartbeats
	for {
		select {
		case msg, ok := <-client.Send:
			if !ok {
				conn.Close(websocket.StatusNormalClosure, "connection closed by hub")
				return
			}
			writeCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}

		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				conn.Close(websocket.StatusPolicyViolation, "ping timeout")
				return
			}

		case <-done:
			return
		}
	}
}