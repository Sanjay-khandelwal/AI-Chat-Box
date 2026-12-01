package llm

import "context"

type Responder interface {
	Respond(context.Context, Prompt) (Response, error)
}

type Streamer interface {
	Stream(context.Context, Prompt, func(string) error) (Response, error)
}
