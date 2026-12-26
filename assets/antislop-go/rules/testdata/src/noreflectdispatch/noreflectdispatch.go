package noreflectdispatch

import (
	"reflect" // want `importing reflect in production code`
)

type DomainEvent interface {
	EventName() string
	isDomainEvent()
}

type OrderPlaced struct{}

func (OrderPlaced) EventName() string { return "order_placed" }
func (OrderPlaced) isDomainEvent()    {}

func BadReflect(x string) int {
	return reflect.ValueOf(x).Len()
}

func BadAnyTypeSwitch(raw any) string {
	switch v := raw.(type) { // want `runtime type switch over any/interface\{\}`
	case string:
		return v
	default:
		return ""
	}
}

func GoodSealedInterfaceSwitch(ev DomainEvent) string {
	switch e := ev.(type) {
	case OrderPlaced:
		return e.EventName()
	default:
		return ""
	}
}

func GoodBoundaryDecoder(raw any) string {
	// SAFETY: boundary decoder handling legacy webhook payload formats.
	switch v := raw.(type) {
	case string:
		return v
	default:
		return ""
	}
}
