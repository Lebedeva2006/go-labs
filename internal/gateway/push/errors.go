package push

import (
	"errors"
	"fmt"
)

var ErrTransport = errors.New("push: transport error")

type StatusError struct{ Code int }

func (e *StatusError) Error() string { return fmt.Sprintf("push: unexpected status %d", e.Code) }

func (e *StatusError) IsClientError() bool { return e.Code >= 400 && e.Code < 500 }
