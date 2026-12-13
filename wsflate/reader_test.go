package wsflate

import (
	"bytes"
	"fmt"
	"io"
	"testing"
)

func TestSuffixedReaderIface(t *testing.T) {
	for _, test := range []struct {
		src io.Reader
		exp bool
	}{
		{
			src: bytes.NewReader(nil),
			exp: true,
		},
		{
			src: io.TeeReader(nil, nil),
			exp: false,
		},
	} {
		t.Run(fmt.Sprintf("%T", test.src), func(t *testing.T) {
			isByteReader := func(r io.Reader) bool {
				_, ok := r.(io.ByteReader)
				return ok
			}
			s := &suffixedReader{
				r: test.src,
			}
			if act, exp := isByteReader(s.iface()), test.exp; act != exp {
				t.Fatalf("unexpected io.ByteReader: %t; want %t", act, exp)
			}
		})
	}
}

// countingDecompressor returns err on the first Read() and counts the calls.
type countingDecompressor struct {
	reads int
	err   error
}

func (d *countingDecompressor) Read(p []byte) (int, error) {
	d.reads++
	return 0, d.err
}

func TestReaderStickyError(t *testing.T) {
	for _, err := range []error{
		io.EOF,
		io.ErrUnexpectedEOF,
	} {
		t.Run(err.Error(), func(t *testing.T) {
			d := &countingDecompressor{err: err}
			r := NewReader(nil, func(io.Reader) Decompressor {
				return d
			})
			p := make([]byte, 1)
			for i := range 2 {
				if _, got := r.Read(p); got != err {
					t.Fatalf(
						"Read() #%d error = %v; want %v",
						i+1, got, err,
					)
				}
			}
			if d.reads != 1 {
				t.Fatalf(
					"decompressor Read() called %d times; want 1",
					d.reads,
				)
			}
		})
	}
}
