package noanycontract

type Raw = any // want `resolves to any/interface\{\}`

type BadHolder struct {
	Payload any // want `struct field in "BadHolder" uses any/interface\{\}`
	Meta    map[string]any
}

type SafeHolder struct {
	// SAFETY: third-party webhook plugin envelope carries opaque driver handle.
	Handle any
}

type GoodHolder struct {
	OrderID string
	Amount  int64
}

func BadParam(x any) {} // want `function parameter uses any/interface\{\}`

func BadReturn() any { return nil } // want `function return type uses any/interface\{\}`

func BadSliceParam(items []interface{}) {} // want `function parameter uses any/interface\{\}`

// Generic type parameter constraints MUST remain allowed.
func GoodGeneric[T any](v T) T { return v }

type CustomValue struct {
	text string
}

// sql.Scanner signature is allowed automatically.
func (c *CustomValue) Scan(src any) error {
	_ = src
	return nil
}

// SAFETY: adapts external callback signature requiring any.
func JustifiedAdapter(x any) any { return x }
