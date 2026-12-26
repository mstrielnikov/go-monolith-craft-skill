package service

import "example.com/ctorcheck/internal/orders/adapters"

func NewApplication() *adapters.Repo {
	return adapters.NewRepo()
}
