package requiresafetycomment

import "unsafe"

type Stringer interface {
	String() string
}

type Order struct {
	ID string
}

func (o Order) String() string { return o.ID }

func BadUnchecked(raw any) Order {
	return raw.(Order) // want `unchecked single-value type assertion can panic`
}

func BadChained(raw any) Order {
	return raw.(Stringer).(Order) // want `chained type assertion`
}

func GoodCommaOk(raw any) (Order, bool) {
	o, ok := raw.(Order)
	return o, ok
}

func GoodSafetyComment(raw any) Order {
	// SAFETY: upstream router only routes Order messages to this handler.
	return raw.(Order)
}

func BadUnsafe(x *int) uintptr {
	return uintptr(unsafe.Pointer(x)) // want `unsafe operation requires a nearby`
}

func GoodUnsafe(x *int) uintptr {
	// SAFETY: pointer is pinned for the duration of this syscall conversion.
	return uintptr(unsafe.Pointer(x))
}
