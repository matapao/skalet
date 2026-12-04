package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/schemas"
)

// Asker answers what an MCP server asks in the middle of a request (MCP's elicitation). Its request is
// {"method":"elicitation/create","params":...}, a form-mode question as the server sent it, held to
// schemas/connector-mcp-elicitation.schema.json; its answer is an ElicitResult, held to
// schemas/connector-mcp-elicitation-answer.schema.json and to the question's own form. Skalet declares form-mode
// elicitation to a server only for a request that has one, and declines a question with none.
type Asker func(ctx context.Context, request json.RawMessage) (json.RawMessage, error)

// The bounds of a server's questions.
const (
	// askRounds bounds the rounds of questions in one request: a 2026 server's input_required answers, an older
	// server's elicitation requests. A provider that needs more than a few answers to finish one call is holding a
	// conversation, which is a runtime's; past it, an older server's question is declined and a 2026 server's request
	// fails.
	askRounds = 4
	// roundRequests bounds what one round of a 2026 server's asks at once: as many as a request's rounds.
	roundRequests = askRounds
	// askWaiting is how many of a request's questions wait for their answers at once: one, as a person answers them,
	// a round's in turn.
	askWaiting = 1
	// askTime bounds the wait for one answer: a person reads a short form and fills it in while the server holds the
	// request open.
	askTime = 10 * time.Minute
)

var (
	declined  = json.RawMessage(`{"action":"decline"}`)
	cancelled = json.RawMessage(`{"action":"cancel"}`)
	errBusy   = errors.New("a question of this request is already waiting for its answer")
)

// asking is ask as a request to a connection puts its questions: askWaiting at a time, and through the Door, when the
// caller has one, as the reply comes back and the call goes out: the question in, the answer out.
func asking(door *appdoor.Gate, route appdoor.Route, ask Asker) Asker {
	if ask == nil {
		return nil
	}
	waiting := make(chan struct{}, askWaiting)
	return func(ctx context.Context, request json.RawMessage) (json.RawMessage, error) {
		select {
		case waiting <- struct{}{}:
		default:
			return nil, errBusy
		}
		defer func() { <-waiting }()
		if door == nil {
			return ask(ctx, request)
		}
		question := route
		question.Direction, question.Operation, question.Exchange = appdoor.In, "elicitation/create", appdoor.ID()
		shown, err := door.Pass(ctx, question, request)
		if err != nil {
			return nil, err
		}
		answer, err := ask(ctx, shown)
		if err != nil {
			return nil, err
		}
		question.Direction = appdoor.Out
		return door.Pass(ctx, question, answer)
	}
}

// question is what a session answers one of its server's questions: its asker's answer, held to the question's form;
// decline when it has no one to ask, or the question is no form Skalet shows; cancel when no answer came.
func (s *mcpSession) question(ctx context.Context, request json.RawMessage) json.RawMessage {
	if s.ask == nil {
		return declined
	}
	form, err := readQuestion(request)
	if err != nil {
		return declined
	}
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	answer, err := s.ask(ctx, request)
	if err != nil || checkAnswer(form, answer) != nil {
		return cancelled
	}
	return answer
}

// CheckAnswer is whether answer answers request, a question an Asker was given, as its form asks: for a caller to
// refuse an answer that doesn't, before it passes it on.
func CheckAnswer(request, answer json.RawMessage) error {
	form, err := readQuestion(request)
	if err != nil {
		return err
	}
	return checkAnswer(form, answer)
}

// readQuestion is a server's question's form, compiled: its schema is one of MCP's restricted ones, which Skalet's
// validator takes but for the older titles of a choice (enumNames), an annotation it drops.
func readQuestion(request json.RawMessage) (*jsonschema.Schema, error) {
	value, err := schemas.Parse("connector-mcp-elicitation", request)
	if err != nil {
		return nil, err
	}
	question, _ := value.(map[string]any)
	params, _ := question["params"].(map[string]any)
	form, _ := params["requestedSchema"].(map[string]any)
	fields, _ := form["properties"].(map[string]any)
	for _, f := range fields {
		if f, ok := f.(map[string]any); ok {
			delete(f, "enumNames")
		}
	}
	return jsonschema.Compile(form)
}

// checkAnswer is whether answer is an answer, and, accepted, its content what form asks.
func checkAnswer(form *jsonschema.Schema, answer json.RawMessage) error {
	value, err := schemas.Parse("connector-mcp-elicitation-answer", answer)
	if err != nil {
		return err
	}
	fields, _ := value.(map[string]any)
	if fields["action"] != "accept" {
		return nil
	}
	content, ok := fields["content"]
	if !ok {
		content = map[string]any{}
	}
	return form.Validate(content)
}
