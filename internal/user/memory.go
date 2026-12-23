package user

import (
	"sync"

	"golang.org/x/crypto/bcrypt"

	"github.com/mesud128/addis-eats-backend/internal/order"
)

// DummyHash is computed once at package initialization.
// Used when looking up unknown phone numbers to equalize response execution time.
var DummyHash []byte

func init() {
	var err error
	DummyHash, err = bcrypt.GenerateFromPassword([]byte("dummy-password-secret"), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
}

type MemoryStore struct {
	mu    sync.RWMutex
	users map[string]User
}

func NewMemoryStore() Store {
	// Pre-hash passwords for seed accounts (cost 10)
	customerHash, _ := bcrypt.GenerateFromPassword([]byte("Customer123!"), bcrypt.DefaultCost)
	courierHash, _ := bcrypt.GenerateFromPassword([]byte("Courier123!"), bcrypt.DefaultCost)
	restaurantHash, _ := bcrypt.GenerateFromPassword([]byte("Restaurant123!"), bcrypt.DefaultCost)

	return &MemoryStore{
		users: map[string]User{
			"0911223344": {
				ID:           "u-7f3a",
				Phone:        order.Phone("0911223344"),
				Role:         RoleCustomer,
				PasswordHash: customerHash,
			},
			"0922334455": {
				ID:           "u-8b4c",
				Phone:        order.Phone("0922334455"),
				Role:         RoleCourier,
				PasswordHash: courierHash,
			},
			"0933445566": {
				ID:           "u-9c5d",
				Phone:        order.Phone("0933445566"),
				Role:         RoleRestaurant,
				PasswordHash: restaurantHash,
			},
		},
	}
}

func (s *MemoryStore) ByPhone(phone string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, ok := s.users[phone]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (s *MemoryStore) ByID(id string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, u := range s.users {
		if u.ID == id {
			return u, nil
		}
	}
	return User{}, ErrNotFound
}
