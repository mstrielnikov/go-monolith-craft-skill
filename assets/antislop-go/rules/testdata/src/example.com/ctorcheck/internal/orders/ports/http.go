package ports

import "example.com/ctorcheck/internal/orders/adapters"

func BadWire() *adapters.Repo {
	return adapters.NewRepo() // want `do not call adapter/infrastructure constructor adapters\.NewRepo outside composition roots`
}
