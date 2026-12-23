package main

import (
	"net/http"

	_ "github.com/mesud128/addis-eats-backend/docs"
	"github.com/mesud128/addis-eats-backend/internal/user"
	httpSwagger "github.com/swaggo/http-swagger"
)

//	@title						Addis Eats API
//	@version					1.0
//	@description				Production food delivery REST API for Addis Ababa built with Go.
//	@contact.name				Addis Eats Engineering Team
//	@host						localhost:8080
//	@BasePath					/
//	@securityDefinitions.apikey	bearerAuth
//	@in							header
//	@name						Authorization
//	@description				Enter 'Bearer ' followed by your signed JWT access token.

type middleware func(http.Handler) http.Handler

// chain applies middleware functions sequentially from outer to inner.
func chain(h http.Handler, m ...middleware) http.Handler {
	for i := len(m) - 1; i >= 0; i-- {
		h = m[i](h)
	}
	return h
}

// routes constructs the main HTTP handler tree, registering endpoints and security wrappers.
func (app *application) routes() http.Handler {
	mux := http.NewServeMux()

	// Helper closure: Protects route with mandatory JWT authentication
	authed := func(h http.HandlerFunc) http.Handler {
		return app.requireAuth(http.HandlerFunc(h))
	}

	// Helper closure: Protects route with mandatory JWT authentication AND role-based allow-lists
	role := func(h http.HandlerFunc, rs ...user.Role) http.Handler {
		return app.requireAuth(app.requireRole(rs...)(http.HandlerFunc(h)))
	}

	// -------------------------------------------------------------------------
	// 1. System, Documentation, & Operational Metrics Endpoints
	// -------------------------------------------------------------------------
	mux.Handle("GET /swagger/", httpSwagger.WrapHandler)
	mux.HandleFunc("GET /v1/health", app.health)
	mux.HandleFunc("GET /v1/metrics", app.metrics)

	// -------------------------------------------------------------------------
	// 2. Authentication Endpoints (Public)
	// -------------------------------------------------------------------------
	mux.HandleFunc("POST /v1/auth/login", app.login)
	mux.HandleFunc("POST /v1/auth/refresh", app.refresh)

	// -------------------------------------------------------------------------
	// 3. Menu / Dishes Endpoints
	// -------------------------------------------------------------------------
	mux.HandleFunc("GET /v1/dishes", app.listDishes)
	mux.HandleFunc("GET /v1/dishes/{id}", app.showDish)

	// Public GET route for serving dish images
	mux.HandleFunc("GET /v1/dishes/{id}/image", app.showDishImage)

	// Protected POST route for uploading dish images (Requires JWT + Restaurant Role)
	mux.Handle("POST /v1/dishes/{id}/image", role(app.uploadDishImage, user.RoleRestaurant))

	// -------------------------------------------------------------------------
	// 4. Order Endpoints (Protected by Authentication & RBAC)
	// -------------------------------------------------------------------------
	// Only customers can place new orders
	mux.Handle("POST /v1/orders", role(app.createOrder, user.RoleCustomer))

	// Any authenticated user can access list/show/patch, but internal logic enforces BOLA ownership
	mux.Handle("GET /v1/orders", authed(app.listOrders))
	mux.Handle("GET /v1/orders/{id}", authed(app.showOrder))
	mux.Handle("PATCH /v1/orders/{id}", authed(app.patchOrder))

	// -------------------------------------------------------------------------
	// 5. Real-Time Streaming Endpoints
	// -------------------------------------------------------------------------
	mux.Handle("POST /v1/stream/ticket", authed(app.createStreamTicket))
	mux.HandleFunc("GET /v1/orders/{id}/stream", app.streamOrderStatus)

	// Fallback route for unmatched URL patterns
	mux.HandleFunc("/", app.notFoundRoute)

	// Global Middleware Pipeline Execution Order:
	// recoverPanic -> requestID -> logRequest -> secureHeaders -> enableCORS -> rateLimit -> Router
	return chain(
		mux,
		app.recoverPanic,
		app.requestID,
		app.logRequest,
		app.secureHeaders,
		app.enableCORS,
		app.rateLimit,
	)
}

func (app *application) notFoundRoute(w http.ResponseWriter, r *http.Request) {
	app.notFound(w, "the requested resource was not found")
}

func (app *application) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, envelope{
		"data": map[string]string{
			"status":      "available",
			"environment": app.config.env,
			"version":     "v1",
		},
	})
}

func (app *application) metrics(w http.ResponseWriter, r *http.Request) {
	openConns, droppedTotal := app.hub.Metrics()
	writeJSON(w, http.StatusOK, envelope{
		"data": map[string]any{
			"open_connections": openConns,
			"dropped_clients":  droppedTotal,
		},
	})
}