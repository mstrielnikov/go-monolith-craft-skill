package nodeprecatedwatermill

import (
	"context"

	"github.com/ThreeDotsLabs/watermill/components/cqrs"
	"github.com/ThreeDotsLabs/watermill/message"
)

func BadWatermillUsage(ctx context.Context, r *message.Router) {
	r.AddNoPublisherHandler("h", "topic", func(*message.Message) error { return nil }) // want `use Router\.AddConsumerHandler instead of deprecated Router\.AddNoPublisherHandler`
	_ = cqrs.NewFacade()                                                               // want `do not use deprecated cqrs\.NewFacade`
	_ = cqrs.NewCommandBus()                                                           // want `use cqrs\.NewCommandBusWithConfig`
	_ = cqrs.NewEventBus()                                                             // want `use cqrs\.NewEventBusWithConfig`
	_ = cqrs.NewCommandProcessor()                                                     // want `use cqrs\.NewCommandProcessorWithConfig`
	_ = cqrs.NewEventProcessor()                                                       // want `use cqrs\.NewEventProcessorWithConfig`
	_ = cqrs.ProtobufMarshaler{}                                                       // want `use cqrs\.ProtoMarshaler`
	_ = message.NewMessage("id-1", message.Payload("ok"))                              // want `use message\.NewMessageWithContext`
}

func GoodWatermillUsage(ctx context.Context, r *message.Router) {
	r.AddConsumerHandler("h", "topic", func(*message.Message) error { return nil })
	_ = cqrs.NewCommandBusWithConfig()
	_ = cqrs.NewEventBusWithConfig()
	_ = cqrs.NewCommandProcessorWithConfig()
	_ = cqrs.NewEventProcessorWithConfig()
	_ = cqrs.ProtoMarshaler{}
	_ = message.NewMessageWithContext(ctx, "id-1", message.Payload("ok"))
}

func GoodNoContextMessage() *message.Message {
	return message.NewMessage("id-2", message.Payload("boot"))
}
