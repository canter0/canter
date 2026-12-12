// Package boundedio reads sized files and object responses under a byte limit.
package boundedio

import (
	"bytes"
	"errors"
	"io"
)

// ErrTooLarge means the reader returned more than the caller's byte budget.
var ErrTooLarge = errors.New("input exceeds byte limit")

// ReadAll treats size as an allocation hint only. It still reads through EOF
// (including any checksum error on the final read) or one byte beyond limit.
// Use it with file or storage metadata, not a client-supplied upload size.
func ReadAll(r io.Reader, size, limit int64) ([]byte, error) {
	if limit < 0 || limit == 1<<63-1 {
		return nil, errors.New("invalid input limit")
	}
	reader := io.LimitReader(r, limit+1)
	var data []byte
	var err error
	if size >= 32<<10 && size <= limit && size <= 64<<20 {
		// ReadFrom reserves MinRead before each read, even the final EOF.
		buf := bytes.NewBuffer(make([]byte, 0, int(size)+bytes.MinRead))
		_, err = buf.ReadFrom(reader)
		data = buf.Bytes()
	} else {
		data, err = io.ReadAll(reader)
	}
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}
