package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/mesud128/addis-eats-backend/internal/delivery"
	"github.com/mesud128/addis-eats-backend/internal/menu"
	"github.com/mesud128/addis-eats-backend/internal/notify"
	"github.com/mesud128/addis-eats-backend/internal/order"
	"github.com/mesud128/addis-eats-backend/internal/user"
	"github.com/mesud128/addis-eats-backend/internal/validator"
)

type createOrderRequest struct {
	Area    string   `json:"area" example:"Bole"`
	Phone   string   `json:"phone" example:"0911223344"`
	DishIDs []string `json:"dish_ids" example:"d1,d2"`
}

func (in *createOrderRequest) Normalise() {
	in.Area = strings.TrimSpace(in.Area)
	p := strings.NewReplacer(" ", "", "-", "").Replace(in.Phone)
	p = strings.TrimPrefix(p, "+251")
	if strings.HasPrefix(p, "251") {
		p = strings.TrimPrefix(p, "251")
	}
	if !strings.HasPrefix(p, "0") && len(p) == 9 {
		p = "0" + p
	}
	in.Phone = p
}

func (in createOrderRequest) Validate(v *validator.Validator) {
	v.Check(in.Phone != "", "phone", "must be provided")
	v.Check(validator.Matches(in.Phone, validator.PhoneRx), "phone", "must be a valid TeleBirr number")
	v.Check(in.Area != "", "area", "must be provided")
	v.Check(validator.In(in.Area, delivery.ServedAreas...), "area", "must be a served delivery area")
	v.Check(len(in.DishIDs) > 0, "dish_ids", "must not be empty")
	v.Check(len(in.DishIDs) <= 50, "dish_ids", "must not contain more than 50 items")
	v.Check(validator.Unique(in.DishIDs), "dish_ids", "must not contain duplicates")
}

type patchOrderRequest struct {
	Status *order.Status `json:"status" example:"preparing"`
}

// @Summary		Create food order
// @Description	Places a new food order. Restricted to customers. User identity is bound directly from verified JWT claims and triggers an asynchronous order confirmation notification.
// @Tags			orders
// @Accept			json
// @Produce		json
// @Security		bearerAuth
// @Param			request	body		createOrderRequest	true	"Order Placement Payload"
// @Success		201		{object}	OrderResponse
// @Failure		400		{object}	ErrorResponse
// @Failure		401		{object}	ErrorResponse
// @Failure		403		{object}	ErrorResponse
// @Failure		422		{object}	ValidationErrorResponse
// @Router			/v1/orders [post]
func (app *application) createOrder(w http.ResponseWriter, r *http.Request) {
	claims, ok := authenticatedUserFrom(r)
	if !ok {
		app.invalidToken(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)

	var in createOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON payload or unknown field")
		return
	}

	in.Normalise()

	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, r, v.Errors)
		return
	}

	items := make([]menu.Dish, 0, len(in.DishIDs))
	vErr := &validator.Error{Fields: make(map[string]string)}
	for _, id := range in.DishIDs {
		d, err := app.dishes.ByID(id)
		if err != nil {
			vErr.Fields["dish_ids"] = fmt.Sprintf("dish %s does not exist", id)
			app.handleError(w, r, vErr)
			return
		}
		items = append(items, d)
	}

	// Bind owner identity directly from verified JWT subject claims.
	o := order.New(claims.Subject, in.Area, string(in.Phone), items)
	loggerFrom(r).Info("order created", "user_id", claims.Subject)

	_, err := o.ComputeTotal()
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	if err := app.orders.Create(&o); err != nil {
		app.handleError(w, r, err)
		return
	}

	// Trigger Non-Blocking Notification Send: Execute order confirmation off the HTTP thread.
	orderID := o.ID
	totalFormatted := fmt.Sprintf("%.2f", float64(o.TotalSantim)/100.0)
	customerPhone := string(o.Phone)
	orderArea := o.Area

	app.background(func(ctx context.Context) {
		n := notify.Notification{
			To: notify.Recipient{
				Email: "customer@example.com",
				Phone: customerPhone,
				Name:  "Valued Customer",
			},
			Template: "order.confirmed",
			Data: map[string]any{
				"OrderID":      orderID,
				"CustomerName": "Valued Customer",
				"Restaurant":   "Addis Eats Kitchen",
				"TotalETB":     totalFormatted,
				"Area":         orderArea,
			},
		}

		dedupKey := fmt.Sprintf("order.confirmed:%s", orderID)
		if err := app.notifier.SendWithRetry(ctx, n, dedupKey); err != nil {
			app.logger.Error("failed to deliver order confirmation notification", "order_id", orderID, "err", err)
		}
	})

	w.Header().Set("Location", "/v1/orders/"+o.ID)
	writeJSON(w, http.StatusCreated, envelope{"data": o})
}

// @Summary		Fetch order details
// @Description	Fetches order details by ID. Enforces BOLA protection; unowned orders return 404 Not Found to prevent ID enumeration.
// @Tags			orders
// @Produce		json
// @Security		bearerAuth
// @Param			id	path		string	true	"Order ID"
// @Success		200	{object}	OrderResponse
// @Failure		401	{object}	ErrorResponse
// @Failure		404	{object}	ErrorResponse
// @Router			/v1/orders/{id} [get]
func (app *application) showOrder(w http.ResponseWriter, r *http.Request) {
	claims, ok := authenticatedUserFrom(r)
	if !ok {
		app.invalidToken(w, r)
		return
	}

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

	// BOLA Check: Return 404 Not Found (NOT 403) when an unowned resource is requested.
	if !app.canView(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": o})
}

// @Summary		List orders
// @Description	Returns a paginated list of orders scoped automatically by JWT caller claims.
// @Tags			orders
// @Produce		json
// @Security		bearerAuth
// @Param			status	query		string	false	"Filter by order status"
// @Param			page	query		int		false	"Page number"	default(1)
// @Param			limit	query		int		false	"Page size"		default(20)
// @Success		200		{object}	DishListResponse
// @Failure		401		{object}	ErrorResponse
// @Router			/v1/orders [get]
func (app *application) listOrders(w http.ResponseWriter, r *http.Request) {
	claims, ok := authenticatedUserFrom(r)
	if !ok {
		app.invalidToken(w, r)
		return
	}

	qs := r.URL.Query()

	page, err := readInt(qs, "page", 1)
	if err != nil || page < 1 {
		app.badRequest(w, "page must be a positive integer")
		return
	}

	limit, err := readInt(qs, "limit", 20)
	if err != nil || limit < 1 {
		app.badRequest(w, "limit must be a positive integer")
		return
	}
	limit = min(limit, 100)

	f := order.Filter{
		Status: readString(qs, "status", ""),
	}

	// Token-driven Collection Scoping: Set filter context from JWT subject claims
	switch user.Role(claims.Role) {
	case user.RoleCustomer:
		f.UserID = claims.Subject
	case user.RoleCourier:
		f.CourierID = claims.Subject
	}

	orders, total, err := app.orders.Page(f, page, limit)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	pages := int(math.Ceil(float64(total) / float64(limit)))
	if pages == 0 {
		pages = 1
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{
		"data": orders,
		"meta": map[string]any{
			"page":  page,
			"limit": limit,
			"total": total,
			"pages": pages,
		},
	})
}

// @Summary		Update order status
// @Description	Updates order status, evaluates state transitions and object ownership, and streams real-time updates via WebSockets.
// @Tags			orders
// @Accept			json
// @Produce		json
// @Security		bearerAuth
// @Param			id		path		string				true	"Order ID"
// @Param			request	body		patchOrderRequest	true	"Status Patch Payload"
// @Success		200		{object}	OrderResponse
// @Failure		400		{object}	ErrorResponse
// @Failure		401		{object}	ErrorResponse
// @Failure		404		{object}	ErrorResponse
// @Failure		409		{object}	ErrorResponse
// @Router			/v1/orders/{id} [patch]
func (app *application) patchOrder(w http.ResponseWriter, r *http.Request) {
	claims, ok := authenticatedUserFrom(r)
	if !ok {
		app.invalidToken(w, r)
		return
	}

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

	if !app.canModify(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	var in patchOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON payload")
		return
	}

	if in.Status == nil {
		app.failedValidation(w, r, map[string]string{"status": "must be provided"})
		return
	}

	updatedOrder, err := app.orders.UpdateStatus(id, *in.Status)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	// Trigger Real-Time WebSocket Push: Broadcast event payload to the order owner
	eventPayload, err := json.Marshal(OrderStatusEvent{
		Type:      "order.status",
		OrderID:   updatedOrder.ID,
		Status:    updatedOrder.Status.String(),
		UpdatedAt: time.Now().UTC(),
	})
	if err == nil {
		app.hub.ToUser(updatedOrder.UserID, eventPayload)
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": updatedOrder})
}