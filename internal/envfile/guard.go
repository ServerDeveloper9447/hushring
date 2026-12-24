package envfile

import (
	"errors"
)

var ErrCircularRef = errors.New("circular reference not allowed")

func CheckNoRefs(entries []Entry) error {
	for _, v := range entries {
		if !v.IsEscaped && v.IsRef {
			return ErrCircularRef
		}
	}
	return nil
}
