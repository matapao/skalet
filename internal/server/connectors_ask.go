package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
)

// A request a page or the owner makes of a connection (a call, a read, a prompt) may meet a
// question its server asks in the middle of it (MCP's elicitation). When the caller says it can answer (ask), Skalet
// answers as MCP 2026 does: the reply says input is required, with the question and an opaque state, and the caller
// sends the same request again with the state and its answer, under inputResponses' "elicitation". The state is a
// credential: bound to the caller and the request, good once, compared in constant time, and gone when it expires.
const (
	// questionWait bounds how long a question waits for its caller to come back with the answer: a person reads a
	// short form and fills it in. The gateway's own bound for an answer is longer.
	questionWait = 5 * time.Minute
	// questionsMax bounds the questions waiting for an answer, every caller's together: each holds a request open at
	// its provider, so a few dozen at once is past what people answer.
	questionsMax = 32
	// askingTime bounds a request that may ask: its provider's time and a person's for each question.
	askingTime = 30 * time.Minute
	// answerKey is the key of a question in the reply's inputRequests, and of its answer in the request's
	// inputResponses: one question waits at a time.
	answerKey = "elicitation"
)

// answering is what a request that may ask carries: whether its caller can answer, and an answer with its state.
type answering struct {
	Ask            bool                       `json:"ask"`
	RequestState   string                     `json:"requestState"`
	InputResponses map[string]json.RawMessage `json:"inputResponses"`
}

// questionBook holds the questions waiting for their callers' answers.
type questionBook struct {
	mu      sync.Mutex
	waiting []*question
}

// question is one, waiting: whose, for which request, under which state, until when, where its answer goes, and
// the request's next steps, which end it when no one waits for them.
type question struct {
	app, digest, state string
	request            json.RawMessage
	expires            time.Time
	answer             chan json.RawMessage
	steps              <-chan step
	cancel             context.CancelFunc
}

// step is the next of a request that may ask: a question, with its state, or its end.
type step struct {
	question json.RawMessage
	state    string
	result   json.RawMessage
	err      error
	ended    bool
}

// hold keeps a question for its caller's answer, and says its state; false when too many wait.
func (b *questionBook) hold(q *question) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.waiting = slices.DeleteFunc(b.waiting, func(w *question) bool { return now.After(w.expires) })
	if len(b.waiting) >= questionsMax {
		return false
	}
	q.state, q.expires = appdoor.ID(), now.Add(questionWait)
	b.waiting = append(b.waiting, q)
	return true
}

// drop forgets a question no answer came for.
func (b *questionBook) drop(q *question) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.waiting = slices.DeleteFunc(b.waiting, func(w *question) bool { return w == q })
}

// take gives the answer to the question its state names, for app's request with digest, once: an answer the
// question's form doesn't take is refused, and the question goes on waiting.
func (b *questionBook) take(app, digest, state string, answer json.RawMessage) (*question, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var found *question
	for _, q := range b.waiting {
		if owner.Equal(q.state, state) {
			found = q
		}
	}
	if found == nil || time.Now().After(found.expires) || found.app != app || found.digest != digest {
		return nil, web.Fail(http.StatusConflict, "No question of this request waits for this answer: it was answered, or it expired.")
	}
	if err := gateway.CheckAnswer(found.request, answer); err != nil {
		return nil, web.Fail(http.StatusBadRequest, "This answer isn't one the question takes: "+err.Error())
	}
	b.waiting = slices.DeleteFunc(b.waiting, func(w *question) bool { return w == found })
	found.answer <- answer
	return found, nil
}

// asking replies to a request that may ask, run with an asker when its caller can answer: with its end, as reply
// says, or with its question. Run goes on in the background between its caller's requests, within askingTime, and
// ends when a caller waiting for its next step leaves. digest names the request, worked out only for one that asks.
func (s *Server) asking(w http.ResponseWriter, r *http.Request, app string, digest func() string, b answering, run func(context.Context, gateway.Asker) (json.RawMessage, error), reply func(json.RawMessage, error)) {
	var steps <-chan step
	var cancel context.CancelFunc
	switch {
	case b.RequestState != "":
		q, err := s.questions.take(app, digest(), b.RequestState, b.InputResponses[answerKey])
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		steps, cancel = q.steps, q.cancel
	case b.Ask:
		steps, cancel = s.begin(r.Context(), app, digest(), run)
	default:
		reply(run(r.Context(), nil))
		return
	}
	select {
	case next := <-steps:
		if next.ended {
			reply(next.result, next.err)
			return
		}
		web.Reply(w, http.StatusOK, map[string]any{"resultType": "input_required",
			"inputRequests": map[string]json.RawMessage{answerKey: next.question}, "requestState": next.state})
	case <-r.Context().Done():
		cancel() // no one waits for it any longer
	}
}

// begin starts run in the background with an asker that puts its questions to the caller, one at a time.
func (s *Server) begin(ctx context.Context, app, digest string, run func(context.Context, gateway.Asker) (json.RawMessage, error)) (<-chan step, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), askingTime)
	steps := make(chan step, 1)
	ask := func(ctx context.Context, request json.RawMessage) (json.RawMessage, error) {
		q := &question{app: app, digest: digest, request: request, answer: make(chan json.RawMessage, 1), steps: steps, cancel: cancel}
		if !s.questions.hold(q) {
			return nil, errors.New("too many questions wait for their answers")
		}
		select {
		case steps <- step{question: request, state: q.state}:
		case <-ctx.Done():
			s.questions.drop(q)
			return nil, ctx.Err()
		}
		timer := time.NewTimer(questionWait)
		defer timer.Stop()
		select {
		case answer := <-q.answer:
			return answer, nil
		case <-timer.C:
		case <-ctx.Done():
		}
		s.questions.drop(q)
		return nil, errors.New("no answer came")
	}
	go func() {
		defer cancel()
		result, err := run(ctx, ask)
		select {
		case steps <- step{ended: true, result: result, err: err}:
		default: // a question no one took is in the way: no one waits for the end either
		}
	}()
	return steps, cancel
}

// requestDigest names a request by what it asks, its JSON canonical, for an answer to come with the same request.
func requestDigest(parts ...any) string {
	for i, part := range parts {
		if raw, ok := part.(json.RawMessage); ok {
			value, err := jsonschema.Decode(raw)
			if err == nil {
				parts[i] = value
			}
		}
	}
	b, _ := json.Marshal(parts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
