package nowidenthenassert

type Order struct {
	ID string
}

func BadVarWiden(o Order) Order {
	var boxed any = o
	return boxed.(Order) // want `widened from a concrete type`
}

func BadShortWiden(o Order) Order {
	boxed := any(o)
	return boxed.(Order) // want `widened from a concrete type`
}

func BadInlineWiden(o Order) Order {
	return any(o).(Order) // want `explicitly widened to any/interface\{\} and immediately type-asserted`
}

func GoodConcrete(o Order) Order {
	return o
}

func GoodBoundaryDecode(raw any) (Order, bool) {
	o, ok := raw.(Order)
	return o, ok
}
