package nounsafemapbag

type Raw = any

type BadMaps struct {
	A map[string]any         // want `map value type is any/interface\{\}`
	B map[string]interface{} // want `map value type is any/interface\{\}`
	C map[string]Raw         // want `map value type is any/interface\{\}`
	D map[any]string         // want `map key type is any/interface\{\}`
}

type GoodMaps[V any] struct {
	Metadata map[string]string
	Generic  map[string]V
	Counts   map[string]int
}

func MakeBad() {
	_ = make(map[string]any) // want `map value type is any/interface\{\}`
}

func MakeGood() {
	_ = make(map[string]string)
}
