package cqrs

type Facade struct{}
type CommandBus struct{}
type EventBus struct{}
type CommandProcessor struct{}
type EventProcessor struct{}
type ProtobufMarshaler struct{}
type ProtoMarshaler struct{}

func NewFacade() *Facade                               { return &Facade{} }
func NewCommandBus() *CommandBus                       { return &CommandBus{} }
func NewCommandBusWithConfig() *CommandBus             { return &CommandBus{} }
func NewEventBus() *EventBus                           { return &EventBus{} }
func NewEventBusWithConfig() *EventBus                 { return &EventBus{} }
func NewCommandProcessor() *CommandProcessor           { return &CommandProcessor{} }
func NewCommandProcessorWithConfig() *CommandProcessor { return &CommandProcessor{} }
func NewEventProcessor() *EventProcessor               { return &EventProcessor{} }
func NewEventProcessorWithConfig() *EventProcessor     { return &EventProcessor{} }
