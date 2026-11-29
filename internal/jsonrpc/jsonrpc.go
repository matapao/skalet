// Package jsonrpc is JSON-RPC 2.0, as Spaces speaks it over every transport: requests, notifications, results and
// errors, with Spaces' own error codes beside JSON-RPC's.
package jsonrpc

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Message is any JSON-RPC message: a request (id and method), a notification (method, no id), or a response (id with
// result or error).
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// IsRequest reports a request: a method and an id.
func (m *Message) IsRequest() bool { return m.Method != "" && len(m.ID) > 0 }

// Error is a JSON-RPC error. Data carries Spaces' word for it: {"code": "expired"}.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    *Data  `json:"data,omitempty"`
}

// Data is what a Spaces error says beside its number.
type Data struct {
	Code string `json:"code"`
}

func (e *Error) Error() string { return e.Message }

// JSON-RPC's own codes.
const (
	ParseError     = -32700
	InvalidRequest = -32600
	MethodNotFound = -32601
	InvalidParams  = -32602
)

// Spaces' errors, by their words.
var words = map[string]int{"protocol": -32010, "expired": -32011, "full": -32012, "forbidden": -32013, "closed": -32014,
	"rate": -32015, "unavailable": -32016, "taken": -32017}

// Fail is a Spaces error by its word: protocol, expired, full, forbidden, closed, rate, unavailable, taken.
func Fail(word, message string) *Error {
	code, ok := words[word]
	if !ok {
		code, word = -32010, "protocol"
	}
	return &Error{Code: code, Message: message, Data: &Data{Code: word}}
}

// Invalid is JSON-RPC's own error for a request it can't take.
func Invalid(code int, message string) *Error { return &Error{Code: code, Message: message} }

// Parse reads one message: "jsonrpc": "2.0", and either a method or a result or an error.
func Parse(data []byte) (*Message, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var m Message
	if err := decoder.Decode(&m); err != nil {
		return nil, Invalid(ParseError, "Invalid JSON.")
	}
	if decoder.More() {
		return nil, Invalid(ParseError, "One message at a time.")
	}
	if m.JSONRPC != "2.0" || (m.Method == "" && m.Result == nil && m.Error == nil) {
		return nil, Invalid(InvalidRequest, "Not a JSON-RPC 2.0 message.")
	}
	if len(m.ID) > 0 && m.ID[0] != '"' && (m.ID[0] < '0' || m.ID[0] > '9') && m.ID[0] != '-' {
		return nil, Invalid(InvalidRequest, "An id is a number or a string.")
	}
	return &m, nil
}

func encode(value any) []byte {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		panic(err) // every value encoded here is Skalet's own, and encodes
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// Notification is a notification's bytes.
func Notification(method string, params any) []byte {
	return encode(struct {
		JSONRPC string `json:"jsonrpc"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{"2.0", method, params})
}

// Request is a request's bytes.
func Request(id int64, method string, params any) []byte {
	return encode(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int64  `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{"2.0", id, method, params})
}

// Result is a result's bytes; a nil result is null.
func Result(id json.RawMessage, result any) []byte {
	return encode(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  any             `json:"result"`
	}{"2.0", id, result})
}

// Failure is an error response's bytes. A request whose id couldn't be read gets a null id.
func Failure(id json.RawMessage, err error) []byte {
	var failure *Error
	if !errors.As(err, &failure) {
		failure = &Error{Code: -32603, Message: "Skalet could not complete that request."}
	}
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return encode(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   *Error          `json:"error"`
	}{"2.0", id, failure})
}
