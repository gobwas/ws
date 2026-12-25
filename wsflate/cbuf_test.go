package wsflate

import (
	"bytes"
	"fmt"
	"io"
	"testing"
)

func TestSuffixReader(t *testing.T) {
	for chunk := 1; chunk < 100; chunk++ {
		var (
			data = []byte("hello, flate!")
			name = fmt.Sprintf("chunk-%d", chunk)
		)
		t.Run(name, func(t *testing.T) {
			r := suffixedReader{
				r: bytes.NewReader(data),
				suffix: [9]byte{
					1, 2, 3,
					4, 5, 6,
					7, 8, 9,
				},
			}
			var (
				act = make([]byte, 0, len(data)+len(r.suffix))
				p   = make([]byte, chunk)
			)
			for len(act) < cap(act) {
				n, err := r.Read(p)
				act = append(act, p[:n]...)
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("unexpected Read() error: %v", err)
				}
			}
			exp := append(data, r.suffix[:]...)
			if !bytes.Equal(act, exp) {
				t.Fatalf("unexpected bytes read: %#q; want %#q", act, exp)
			}
		})
	}
}

type stubByteReader struct {
	data   []byte
	pos    int
	eofVal byte
	err    error
}

func (r *stubByteReader) Read(p []byte) (int, error) {
	panic("unexpected Read() call")
}

func (r *stubByteReader) ReadByte() (byte, error) {
	if r.pos < len(r.data) {
		b := r.data[r.pos]
		r.pos++
		return b, nil
	}
	if r.err != nil {
		return r.eofVal, r.err
	}
	return r.eofVal, io.EOF
}

func TestSuffixedReaderReadByte(t *testing.T) {
	suffix := [9]byte{
		1, 2, 3,
		4, 5, 6,
		7, 8, 9,
	}
	customErr := fmt.Errorf("read failed")
	for _, test := range []struct {
		name string
		src  io.Reader
		exp  []byte
		err  error
	}{
		{
			name: "non-empty",
			src:  bytes.NewReader([]byte("hello, flate!")),
			exp:  append([]byte("hello, flate!"), suffix[:]...),
		},
		{
			name: "empty",
			src:  bytes.NewReader(nil),
			exp:  suffix[:],
		},
		{
			name: "nonzero byte on eof",
			src: &stubByteReader{
				data:   []byte("ab"),
				eofVal: 0xff,
			},
			exp: append([]byte("ab"), suffix[:]...),
		},
		{
			name: "non-eof error",
			src: &stubByteReader{
				data: []byte("ab"),
				err:  customErr,
			},
			exp: []byte("ab"),
			err: customErr,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := suffixedReader{
				r:      test.src,
				suffix: suffix,
			}
			var act []byte
			for {
				b, err := r.ReadByte()
				if err == io.EOF {
					break
				}
				if err != nil {
					if err != test.err {
						t.Fatalf(
							"unexpected ReadByte() error: %v; want %v",
							err, test.err,
						)
					}
					if !bytes.Equal(act, test.exp) {
						t.Fatalf(
							"unexpected bytes before error: %#x; want %#x",
							act, test.exp,
						)
					}
					return
				}
				act = append(act, b)
			}
			if test.err != nil {
				t.Fatalf(
					"expected error %v; got io.EOF",
					test.err,
				)
			}
			if !bytes.Equal(act, test.exp) {
				t.Fatalf(
					"unexpected bytes read: %#x; want %#x",
					act, test.exp,
				)
			}
		})
	}
}

func TestCBuf(t *testing.T) {
	for _, test := range []struct {
		name    string
		stream  [][]byte
		expBody []byte
		expTail []byte
	}{
		{
			stream: [][]byte{
				{1}, {2}, {3}, {4},
			},
			expTail: []byte{1, 2, 3, 4},
		},
		{
			stream: [][]byte{
				{1, 2}, {3, 4},
			},
			expTail: []byte{1, 2, 3, 4},
		},
		{
			stream: [][]byte{
				{1, 2, 3}, {4, 5, 6},
			},
			expBody: []byte{1, 2},
			expTail: []byte{3, 4, 5, 6},
		},
		{
			stream: [][]byte{
				{1, 2, 3, 4}, {5, 6, 7, 8},
			},
			expBody: []byte{1, 2, 3, 4},
			expTail: []byte{5, 6, 7, 8},
		},
		{
			stream: [][]byte{
				{1, 2, 3, 4, 5}, {6, 7, 8, 9, 10},
			},
			expBody: []byte{1, 2, 3, 4, 5, 6},
			expTail: []byte{7, 8, 9, 10},
		},
		{
			stream: [][]byte{
				{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			},
			expBody: []byte{1, 2, 3, 4, 5, 6},
			expTail: []byte{7, 8, 9, 10},
		},
		{
			name: "xxx",
			stream: [][]byte{
				{1, 2, 3, 4, 5}, {6},
			},
			expBody: []byte{1, 2},
			expTail: []byte{3, 4, 5, 6},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var buf bytes.Buffer
			w := &cbuf{
				dst: &buf,
			}
			for _, bts := range test.stream {
				n, err := w.Write(bts)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if act, exp := n, len(bts); act != exp {
					t.Fatalf(
						"unexpected number of bytes written: %d; want %d",
						act, exp,
					)
				}
			}
			if act, exp := w.buf[:], test.expTail; !bytes.Equal(act, exp) {
				t.Errorf(
					"unexpected tail: %v; want %v",
					act, exp,
				)
			}
			if act, exp := buf.Bytes(), test.expBody; !bytes.Equal(act, exp) {
				t.Errorf(
					"unexpected body: %v; want %v",
					act, exp,
				)
			}
		})
	}
}

func BenchmarkCBuf(b *testing.B) {
	for _, test := range []struct {
		name  string
		chunk []byte
	}{
		{
			chunk: []byte{1, 2, 3, 4, 5},
		},
		{
			chunk: []byte{1, 2, 3, 4},
		},
	} {
		b.Run(test.name, func(b *testing.B) {
			w := &cbuf{
				dst: io.Discard,
			}
			for b.Loop() {
				w.Write(test.chunk)
			}
		})
	}
}
