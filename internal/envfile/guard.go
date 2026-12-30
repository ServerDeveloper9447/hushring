package envfile

import (
	"bytes"
	"errors"

	"github.com/ServerDeveloper9447/hushring/internal/protocol"
)

var ErrCircularRef = errors.New("circular reference not allowed")

func CheckValue(val []byte) ([]byte, error) {
	if bytes.HasPrefix(val, []byte(`\`+protocol.Scheme+"://")) {
		return bytes.TrimPrefix(val, []byte(`\`)), nil
	}
	if bytes.HasPrefix(val, []byte(protocol.Scheme+"://")) {
		return nil, ErrCircularRef
	}
	return val, nil
}

func CheckNoRefs(entries []Entry) error {
	for _, v := range entries {
		if !v.IsEscaped && v.IsRef {
			return ErrCircularRef
		}
	}
	return nil
}
