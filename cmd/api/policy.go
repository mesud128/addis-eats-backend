package main

import (
	"github.com/mesud128/addis-eats-backend/internal/auth"
	"github.com/mesud128/addis-eats-backend/internal/menu"
	"github.com/mesud128/addis-eats-backend/internal/order"
	"github.com/mesud128/addis-eats-backend/internal/user"
)

// canView evaluates object-level read permissions (Gate 3 - BOLA Defense).
//
// Student Teaching Note:
// - Customer: Can only view an order if they created it (o.UserID == claims.Subject).
// - Courier: Can view an order if assigned to them or if unassigned (available for pickup).
// - Restaurant: Has platform-wide visibility to inspect active orders.
func (app *application) canView(claims *auth.Claims, o order.Order) bool {
	if claims == nil {
		return false
	}

	switch user.Role(claims.Role) {
	case user.RoleCustomer:
		return o.UserID == claims.Subject
	case user.RoleCourier:
		return o.CourierID == claims.Subject || o.CourierID == ""
	case user.RoleRestaurant:
		return true
	default:
		return false
	}
}

// canModify evaluates object-level write permissions (Gate 3 - BOLA Defense).
//
// - Courier: Can update workflow status for assigned or unassigned orders.
// - Restaurant: Can update status for any order.
// - Customer: Can only cancel their own order while it is still in the 'placed' status.
func (app *application) canModify(claims *auth.Claims, o order.Order) bool {
	if claims == nil {
		return false
	}

	switch user.Role(claims.Role) {
	case user.RoleCourier:
		return o.CourierID == claims.Subject || o.CourierID == ""
	case user.RoleRestaurant:
		return true
	case user.RoleCustomer:
		return o.UserID == claims.Subject && o.Status == order.StatusPlaced
	default:
		return false
	}
}

// canModifyDish evaluates write permissions for restaurant menu assets.
// Ensures only users holding the 'restaurant' role can upload or alter dish images.
func (app *application) canModifyDish(claims *auth.Claims, d menu.Dish) bool {
	if claims == nil {
		return false
	}

	return user.Role(claims.Role) == user.RoleRestaurant
}