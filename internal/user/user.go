package user

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

var ErrNotFound = errors.New("user not found")

type Role string

const (
	RoleCustomer   Role = "customer"
	RoleCourier    Role = "courier"
	RoleRestaurant Role = "restaurant"
)

// User represents an authenticated account in the system.
type User struct {
	ID           string `json:"id"`
	Phone        Phone  `json:"-"`
	Role         Role   `json:"role"`
	PasswordHash []byte `json:"-"`
}

func (u *User) PasswordMatches(plaintext string) bool {
	err := bcrypt.CompareHashAndPassword(u.PasswordHash, []byte(plaintext))
	return err == nil
}

type Store interface {
	ByPhone(phone string) (User, error)
	ByID(id string) (User, error)
}
