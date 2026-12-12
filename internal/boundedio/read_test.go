package boundedio

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type finalError struct{ io.Reader }

func (r finalError) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

func TestSizeHintNeverOverridesReaderOrBudget(t *testing.T) {
	const limit = 128 << 10
	buf := bytes.Repeat([]byte("x"), limit+10)
	for _, size := range []int64{-1, 1, 64 << 10, limit, 1 << 40} {
		for _, n := range []int{0, limit / 2, limit, limit + 10} {
			reader := bytes.NewReader(buf[:n])
			got, err := ReadAll(reader, size, limit)
			if n > limit {
				if !errors.Is(err, ErrTooLarge) || got != nil || reader.Len() != n-limit-1 {
					t.Fatalf("hint %d overflow: len=%d remaining=%d err=%v", size, len(got), reader.Len(), err)
				}
			} else if err != nil || !bytes.Equal(got, buf[:n]) {
				t.Fatalf("hint %d, length %d: %v", size, n, err)
			}
		}
		if data, err := ReadAll(finalError{bytes.NewReader(buf[:limit])}, size, limit); !errors.Is(err, io.ErrUnexpectedEOF) || data != nil {
			t.Fatalf("hint %d: lost final error %v", size, err)
		}
	}
}
