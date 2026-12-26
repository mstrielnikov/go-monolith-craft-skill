package grpc

type DialOption interface{}

func WithInsecure() DialOption                                 { return nil }
func WithTransportCredentials(creds any) DialOption            { return nil }
func NewClient(target string, opts ...DialOption) (any, error) { return nil, nil }
