package acp

import (
	"encoding/json"
	"errors"
	"fmt"
)

var (
	// ErrNotSupported reports an operation unavailable on this connection.
	ErrNotSupported = errors.New("acp: operation not supported")
	// ErrUnsupportedVersion reports an incompatible agent protocol version.
	ErrUnsupportedVersion = errors.New("acp: unsupported protocol version")
	// ErrClosed reports a closed connection.
	ErrClosed = errors.New("acp: connection closed")
)

// RPCError is a JSON-RPC error returned by the agent or client.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Error implements error.
func (e *RPCError) Error() string {
	return fmt.Sprintf("acp: RPC error %d: %s", e.Code, e.Message)
}

// IsAuthRequired reports whether the agent requires authentication.
func IsAuthRequired(err error) bool {
	var rpcError *RPCError
	return errors.As(err, &rpcError) && rpcError != nil && rpcError.Code == -32000
}
