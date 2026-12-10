package push

import (
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
)

var ErrTransport = errors.New("push: transport error")

type StatusError struct{ Code int }

func (e *StatusError) Error() string { return fmt.Sprintf("push: unexpected status %d", e.Code) }

func (e *StatusError) IsClientError() bool { return e.Code >= 400 && e.Code < 500 }

type RPCError struct {
	Code codes.Code
	Err  error
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("push: rpc failed: code=%s: %v", e.Code, e.Err)
}

func (e *RPCError) Unwrap() error { return e.Err }

func (e *RPCError) IsTransient() bool {
	switch e.Code {
	case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted:
		return true
	default:
		return false
	}
}

func (e *RPCError) Is(target error) bool {
	return target == ErrTransport && e.IsTransient()
}
