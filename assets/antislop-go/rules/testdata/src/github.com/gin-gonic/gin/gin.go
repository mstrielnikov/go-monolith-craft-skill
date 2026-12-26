package gin

type Engine struct{}

func New() *Engine                                    { return &Engine{} }
func (e *Engine) Run(addr ...string) error            { return nil }
func (e *Engine) RunTLS(addr, cert, key string) error { return nil }
