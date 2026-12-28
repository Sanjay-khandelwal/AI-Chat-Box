package conversation

import "context"

type Repository interface {
	List(context.Context, string) ([]Summary, error)
	Create(context.Context, Conversation) (Conversation, error)
	Get(context.Context, string, string) (Conversation, error)
	AppendMessage(context.Context, string, string, Message) error
	Delete(context.Context, string, string) error
}
