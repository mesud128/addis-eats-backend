package user

import (
	"errors"

	"golang.org/x/crypto/bcrypt"

	"github.com/mesud128/addis-eats-backend/internal/order"
)

var ErrNotFound = errors.New("user not found")

type Role string

const (
	RoleCustomer   Role = "customer"
	RoleCourier    Role = "courier"
	RoleRestaurant Role = "restaurant"
)

// User represents an authenticated account in the system.
// Phone uses order.Phone for automatic slog log redaction.
type User struct {
	ID           string      `json:"id"`
	Phone        order.Phone `json:"-"`
	Role         Role        `json:"role"`
	PasswordHash []byte      `json:"-"`
}

func (u *User) PasswordMatches(plaintext string) bool {
	err := bcrypt.CompareHashAndPassword(u.PasswordHash, []byte(plaintext))
	return err == nil
}

type Store interface {
	ByPhone(phone string) (User, error)
	ByID(id string) (User, error)
}
