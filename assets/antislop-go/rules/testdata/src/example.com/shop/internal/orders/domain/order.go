package domain

import (
	"database/sql"                              // want `domain layer must remain pure`
	"example.com/shop/internal/orders/adapters" // want `domain layer must not import outer`
	"net/http"                                  // want `domain layer must remain pure`
)

type Order struct {
	ID string
}

var (
	_ *sql.DB
	_ http.Handler
	_ *adapters.Repo
)
