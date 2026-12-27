package order

import (
	"errors"
	"time"

	"github.com/mesud128/addis-eats-backend/internal/delivery"
	"github.com/mesud128/addis-eats-backend/internal/menu"
	"github.com/mesud128/addis-eats-backend/internal/user"
)

var (
	ErrNotFound      = errors.New("order not found")
	ErrEmptyOrder = errors.New("order must contain at least one item")
)

type Order struct {
	ID          string      `json:"id"`
	UserID      string      `json:"user_id"`
	CourierID   string      `json:"courier_id,omitempty"`
	Area        string      `json:"area"`
	Phone       user.Phone  `json:"phone"`
	Items       []menu.Dish `json:"items"`
	TotalSantim int         `json:"total_santim"`
	Status      Status      `json:"status"`
	PlacedAt    time.Time   `json:"created_at"`
}

// New constructs a clean, valid Order domain struct bound to the authenticated user ID.
func New(userID, area, phone string, items []menu.Dish) Order {
	return Order{
		UserID:    userID,
		Area:      area,
		Phone:     user.Phone(phone),
		Items:     items,
		Status:    StatusPlaced,
		PlacedAt:  time.Now().UTC(),
	}
}

// Store defines all database operations for the order domain.
type Store interface {
	Create(o *Order) error
	ByID(id string) (Order, error)
	Page(f Filter, page, limit int) ([]Order, int, error) // Added Page signature
	UpdateStatus(id string, newStatus Status) (Order, error)
}


// ComputeTotal calculates pricing, 5% service fees, and delivery fees.
// TEACHING NOTE: Pricing logic is calculated on the server using validated dish data.
// Clients must never supply item prices or totals in request payloads.
func (o *Order) ComputeTotal() (int, error) {
	if len(o.Items) == 0 {
		return 0, ErrEmptyOrder
	}

	subtotal := 0
	for _, item := range o.Items {
		subtotal += item.PriceSantim
	}

	serviceFee := int(float64(subtotal) * 0.05)

	deliveryFee := 0
	if subtotal < 50000 { // Free delivery for subtotals >= 50,000 santim (500 ETB)
		fee, err := delivery.FeeSantim(o.Area)
		if err != nil {
			return 0, err
		}
		deliveryFee = fee
	}

	o.TotalSantim = subtotal + serviceFee + deliveryFee
	return o.TotalSantim, nil
}
