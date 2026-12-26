package nocontextinstruct

import "context"

type BadService struct {
	ctx context.Context // want `do not store context\.Context in struct "BadService"`
}

type SafeEnvelope struct {
	// SAFETY: message envelope carries per-message cancellation context for single publish.
	ctx context.Context
}

type GoodService struct {
	name string
}

func (g *GoodService) Execute(ctx context.Context) error {
	_ = ctx
	return nil
}
