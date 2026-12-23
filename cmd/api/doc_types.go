package main

import (
	"time"

	"github.com/mesud128/addis-eats-backend/internal/menu"
	"github.com/mesud128/addis-eats-backend/internal/order"
)

type DishListResponse struct {
	Data []menu.Dish    `json:"data"`
	Meta map[string]any `json:"meta"`
}

type DishResponse struct {
	Data menu.Dish `json:"data"`
}

type OrderResponse struct {
	Data order.Order `json:"data"`
}

type ErrorResponse struct {
	Error map[string]string `json:"error"`
}

type ValidationErrorResponse struct {
	Error map[string]any `json:"error"`
}

// OrderStatusEvent models real-time order status payloads broadcast over WebSockets.
type OrderStatusEvent struct {
	Type      string    `json:"type" example:"order.status"`
	OrderID   string    `json:"order_id" example:"o-7f3a9c21"`
	Status    string    `json:"status" example:"preparing"`
	UpdatedAt time.Time `json:"updated_at"`
}