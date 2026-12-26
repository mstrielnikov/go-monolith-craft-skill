package message

import "context"

type Payload []byte

type Message struct {
	UUID    string
	Payload Payload
}

func NewMessage(uuid string, payload Payload) *Message {
	return &Message{UUID: uuid, Payload: payload}
}

func NewMessageWithContext(ctx context.Context, uuid string, payload Payload) *Message {
	_ = ctx
	return &Message{UUID: uuid, Payload: payload}
}

type Router struct{}

func (r *Router) AddNoPublisherHandler(name, topic string, fn func(*Message) error) {}
func (r *Router) AddConsumerHandler(name, topic string, fn func(*Message) error)    {}
