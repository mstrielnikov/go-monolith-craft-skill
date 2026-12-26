package good

type UserShape struct{} // want `rename symbol "UserShape"`

type SessionManager struct{} // want `rename type "SessionManager"`

type DateHelper struct{} // want `rename type "DateHelper"`

type Order struct {
	ID       string
	Metadata map[string]string
}

func ParseShape() {} // want `rename symbol "ParseShape"`

func PlaceOrder() Order { return Order{} }
