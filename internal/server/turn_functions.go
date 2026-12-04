package server

// An app's turn may offer its agent functions its page answers itself, from the request that started the turn: an
// app's tools are its page's functions. Each call goes to that request's stream as an event, its input held to the
// function's schema first, and the page answers it at /answer while the turn lasts.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"time"

	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/toolgraph"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

const (
	// maxFunctions bounds what a turn offers: an agent picks among a few dozen at most.
	maxFunctions = 32
	// functionInputBytes bounds one function's input schema: a call's arguments described, not a document.
	functionInputBytes = 64 << 10
	// turnFunctionsBytes is what a turn's functions may add to its request: each one's schema, its description escaped
	// as JSON may write it (schemas/assistant-turn holds it to 1024 characters), and its name and hints.
	turnFunctionsBytes = maxFunctions * (functionInputBytes + 6*1024 + 1<<10)
	// functionWait bounds how long a call waits for its answer: a page may ask the person first. The runtimes wait a
	// minute longer (tasksandbox.ToolWait), so the agent hears Skalet's own answer when none comes.
	functionWait = tasksandbox.ToolWait - time.Minute
	// functionAnswerBytes bounds an answer, as a connector's reply is bounded (appdoor.MaxPacket).
	functionAnswerBytes = 4 << 20
)

// turnFunction is one function a turn offers its agent, named <app>__<name>.
type turnFunction struct {
	name   string // the app's own name for it, which its call event carries
	spec   map[string]any
	input  *jsonschema.Schema
	output *jsonschema.Schema // what its answers hold to, when it declares one: MCP's outputSchema
}

// functionCall is a call waiting for its app's answer.
type functionCall struct {
	app    string
	answer chan json.RawMessage
}

// turnFunctions are the functions an app's turn offers, by the name the agent calls them, each checked as a declared
// tool is: a name no other of the app's tools has and no reserved one, an object's schema that Skalet compiles.
func (o *ownerTools) turnFunctions(app string, raw []json.RawMessage) (map[string]*turnFunction, error) {
	functions := map[string]*turnFunction{}
	if len(raw) == 0 {
		return functions, nil
	}
	if app == "" {
		return nil, web.Fail(http.StatusBadRequest, "Only an app's turn offers functions.")
	}
	for _, item := range raw {
		var f struct {
			Name, Description string
			Input, Output     json.RawMessage
			Annotations       json.RawMessage
		}
		if json.Unmarshal(item, &f) != nil || len(f.Input) > functionInputBytes || len(f.Output) > functionInputBytes {
			return nil, web.Fail(http.StatusBadRequest, "Invalid function.")
		}
		name := app + "__" + f.Name
		if manifest.ReservedTool(f.Name) || functions[name] != nil {
			return nil, web.Fail(http.StatusBadRequest, "A function may not be called "+f.Name+": the name is reserved or taken.")
		}
		schema, ok := objectSchema(f.Input)
		if !ok {
			return nil, web.Fail(http.StatusBadRequest, "The input of "+f.Name+" must be an object's JSON Schema that Skalet compiles.")
		}
		spec := map[string]any{"name": name, "description": f.Description, "inputSchema": f.Input}
		fn := &turnFunction{name: f.Name, spec: spec, input: schema}
		if f.Output != nil {
			if fn.output, ok = objectSchema(f.Output); !ok {
				return nil, web.Fail(http.StatusBadRequest, "The output of "+f.Name+" must be an object's JSON Schema that Skalet compiles.")
			}
			spec["outputSchema"] = f.Output
		}
		if len(f.Annotations) > 0 {
			spec["annotations"] = f.Annotations
		}
		functions[name] = fn
	}
	return functions, nil
}

// objectSchema is raw compiled, if it is an object's JSON Schema, as MCP's inputSchema and outputSchema are.
func objectSchema(raw json.RawMessage) (*jsonschema.Schema, bool) {
	value, err := jsonschema.Decode(raw)
	var schema *jsonschema.Schema
	if err == nil {
		schema, err = jsonschema.Compile(value)
	}
	kind, _ := value.(map[string]any)
	return schema, err == nil && kind != nil && kind["type"] == "object"
}

// offer gives turn's agent the turn's functions, and the graph that arranges what it may call and ask, if any.
func (o *ownerTools) offer(turn string, functions map[string]*turnFunction, graph *toolgraph.Compiled) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if a := o.opens[turn]; a != nil {
		a.functions, a.graph, a.asked = functions, graph, &askTree{}
		if graph != nil {
			a.asked.most = graph.MostAsks()
		}
	}
}

// callFunction sends a call to the request that started the turn and waits for its answer, the turn's end, or
// functionWait. Its input holds to the function's schema before anything is sent.
func (o *ownerTools) callFunction(ctx context.Context, access *turnAccess, f *turnFunction, args json.RawMessage) map[string]any {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	value, err := jsonschema.Decode(args)
	if err == nil {
		err = f.input.Validate(value)
	}
	if err != nil {
		return toolError("The input of " + f.name + " isn't right: " + err.Error())
	}
	id := rand.Text()
	call := &functionCall{app: access.app, answer: make(chan json.RawMessage, 1)}
	o.mu.Lock()
	if o.calls == nil {
		o.calls = map[string]*functionCall{}
	}
	o.calls[id] = call
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		delete(o.calls, id)
		o.mu.Unlock()
	}()
	wait, cancel := context.WithTimeout(ctx, functionWait)
	defer cancel()
	event := map[string]any{"id": id, "name": f.name, "arguments": args}
	if access.run != "" {
		event["run"] = access.run // the agent that answers for a node made it
	}
	select {
	case access.events <- viewEvent{name: "call", value: event}:
	case <-wait.Done():
		return toolError("The app could not be asked.")
	}
	select {
	case raw := <-call.answer:
		var answer struct {
			Result json.RawMessage `json:"result"`
			Error  *string         `json:"error"`
		}
		_ = json.Unmarshal(raw, &answer)
		if answer.Error != nil {
			return toolError(*answer.Error)
		}
		result := map[string]any{"content": []map[string]string{{"type": "text", "text": string(answer.Result)}}}
		var structured map[string]any
		if json.Unmarshal(answer.Result, &structured) == nil && structured != nil {
			result["structuredContent"] = structured
		}
		if f.output != nil {
			value, err := jsonschema.Decode(answer.Result)
			if err == nil && structured != nil {
				err = f.output.Validate(value)
			}
			if err != nil || structured == nil {
				return toolError("The app's answer to " + f.name + " doesn't hold to its output.")
			}
		}
		return result
	case <-wait.Done():
		return toolError("The app did not answer.")
	}
}

// answerFunction takes app's answer to one of its turns' calls: once, and only from the app the call was made to.
func (s *Server) answerFunction(w http.ResponseWriter, r *http.Request, app string) {
	data, err := web.ReadJSON(r, functionAnswerBytes)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("function-answer", data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return
	}
	var answer struct{ ID string }
	_ = json.Unmarshal(data, &answer)
	o := s.owner
	o.mu.Lock()
	call := o.calls[answer.ID]
	o.mu.Unlock()
	if call == nil || call.app != app {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "No call is waiting for that answer."))
		return
	}
	select {
	case call.answer <- data:
		w.WriteHeader(http.StatusNoContent)
	default:
		web.ReplyError(w, web.Fail(http.StatusConflict, "That call was already answered."))
	}
}
