package app

import (
	"example.com/shop/internal/orders/adapters" // want `application/usecase layer must not import delivery ports`
	"example.com/shop/internal/orders/domain"
	"net/http" // want `application/usecase layer must depend on domain/port interfaces`
)

type Command struct {
	Order domain.Order
}

var (
	_ http.Handler
	_ *adapters.Repo
)
