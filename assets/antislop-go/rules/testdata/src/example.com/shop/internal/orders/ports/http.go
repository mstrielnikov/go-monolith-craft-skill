package ports

import (
	"example.com/shop/internal/orders/adapters" // want `ports/interface layer must not import adapters or infrastructure`
	"example.com/shop/internal/orders/app"
	"net/http"
)

type Server struct {
	Cmd app.Command
}

var (
	_ http.Handler
	_ *adapters.Repo
)
