package ws

import (
	"bufio"
	"io"
	"net/textproto"
	"net/url"
	"testing"

	"github.com/gobwas/httphead"
)

type httpVersionCase struct {
	in    []byte
	major int
	minor int
	ok    bool
}

var httpVersionCases = []httpVersionCase{
	{
		in:    []byte("HTTP/1.1"),
		major: 1,
		minor: 1,
		ok:    true,
	},
	{
		in:    []byte("HTTP/1.0"),
		major: 1,
		minor: 0,
		ok:    true,
	},
	{
		in:    []byte("HTTP/1.2"),
		major: 1,
		minor: 2,
		ok:    true,
	},
	{
		in:    []byte("HTTP/9.9"),
		major: 9,
		minor: 9,
		ok:    true,
	},
	{
		// RFC9112 section 2.3: HTTP-version = HTTP-name "/" DIGIT "." DIGIT.
		in: []byte("HTTP/42.1092"),
		ok: false,
	},
	{
		in: []byte("HTTP/1.10"),
		ok: false,
	},
	{
		in: []byte("HTTP/2"),
		ok: false,
	},
	{
		in: []byte("HTTP/1."),
		ok: false,
	},
	{
		// ':' to '?' share the high bits 0011 with the digits.
		in: []byte("HTTP/1.?"),
		ok: false,
	},
	{
		in: []byte("HTTP/1,1"),
		ok: false,
	},
	{
		// HTTP-name is case-sensitive.
		in: []byte("http/1.1"),
		ok: false,
	},
	{
		in: []byte("HTTP/1.1 "),
		ok: false,
	},
	{
		in: []byte(""),
		ok: false,
	},
}

func TestParseHttpVersion(t *testing.T) {
	for _, c := range httpVersionCases {
		t.Run(string(c.in), func(t *testing.T) {
			major, minor, ok := httpParseVersion(c.in)
			if major != c.major || minor != c.minor || ok != c.ok {
				t.Errorf(
					"parseHttpVersion([]byte(%q)) = %v, %v, %v; want %v, %v, %v",
					string(c.in), major, minor, ok, c.major, c.minor, c.ok,
				)
			}
		})
	}
}

func TestParseHttpResponseLine(t *testing.T) {
	for _, test := range []struct {
		line   string
		major  int
		minor  int
		status int
		reason string
		err    error
	}{
		{
			line:   "HTTP/1.1 101 Switching Protocols",
			major:  1,
			minor:  1,
			status: 101,
			reason: "Switching Protocols",
		},
		{
			line:   "HTTP/1.0 400 Bad Request",
			major:  1,
			minor:  0,
			status: 400,
			reason: "Bad Request",
		},
		{
			line:   "HTTP/1.1 101 ",
			major:  1,
			minor:  1,
			status: 101,
			reason: "",
		},
		{
			// RFC9112 section 4: status-code = 3DIGIT.
			line: "HTTP/1.1 1010 Switching Protocols",
			err:  ErrMalformedResponse,
		},
		{
			line: "HTTP/1.1 10 Switching Protocols",
			err:  ErrMalformedResponse,
		},
		{
			// Wraps around to 101 when summed into an int64.
			line: "HTTP/1.1 18446744073709551717 Switching Protocols",
			err:  ErrMalformedResponse,
		},
		{
			// ':' to '?' share the high bits 0011 with the digits.
			line: "HTTP/1.1 1?1 Switching Protocols",
			err:  ErrMalformedResponse,
		},
		{
			line: "HTTP/1.1 abc Switching Protocols",
			err:  ErrMalformedResponse,
		},
		{
			line: "HTTP/1.10 101 Switching Protocols",
			err:  ErrMalformedResponse,
		},
		{
			line: "HTTP/1.1 101",
			err:  ErrMalformedResponse,
		},
	} {
		t.Run(test.line, func(t *testing.T) {
			resp, err := httpParseResponseLine([]byte(test.line))
			if err != test.err {
				t.Fatalf(
					"httpParseResponseLine(%q) error = %v; want %v",
					test.line, err, test.err,
				)
			}
			if err != nil {
				return
			}
			if resp.major != test.major || resp.minor != test.minor {
				t.Errorf(
					"httpParseResponseLine(%q) version = %d.%d; want %d.%d",
					test.line, resp.major, resp.minor, test.major, test.minor,
				)
			}
			if resp.status != test.status {
				t.Errorf(
					"httpParseResponseLine(%q) status = %d; want %d",
					test.line, resp.status, test.status,
				)
			}
			if string(resp.reason) != test.reason {
				t.Errorf(
					"httpParseResponseLine(%q) reason = %q; want %q",
					test.line, resp.reason, test.reason,
				)
			}
		})
	}
}

func TestParseHttpHeaderLine(t *testing.T) {
	for _, test := range []struct {
		line  string
		key   string
		value string
		ok    bool
	}{
		{
			line:  "Host: example.com",
			key:   "Host",
			value: "example.com",
			ok:    true,
		},
		{
			line:  "sec-websocket-key: dGhlIHNhbXBsZSBub25jZQ==",
			key:   "Sec-Websocket-Key",
			value: "dGhlIHNhbXBsZSBub25jZQ==",
			ok:    true,
		},
		{
			// RFC9112 section 5.1: no whitespace is allowed between
			// the field name and the colon.
			line: "Host : example.com",
		},
		{
			line: " Host: example.com",
		},
		{
			line: "\tHost: example.com",
		},
		{
			line: ": example.com",
		},
		{
			line: "Ho st: example.com",
		},
		{
			line: "Host@: example.com",
		},
		{
			line: "Host example.com",
		},
	} {
		t.Run(test.line, func(t *testing.T) {
			k, v, ok := httpParseHeaderLine([]byte(test.line))
			if ok != test.ok {
				t.Fatalf(
					"httpParseHeaderLine(%q) ok = %v; want %v",
					test.line, ok, test.ok,
				)
			}
			if !ok {
				return
			}
			if string(k) != test.key || string(v) != test.value {
				t.Errorf(
					"httpParseHeaderLine(%q) = %q, %q; want %q, %q",
					test.line, k, v, test.key, test.value,
				)
			}
		})
	}
}

func TestHeaderNames(t *testing.T) {
	testCases := []struct {
		have, want string
	}{
		{
			have: headerHost,
			want: headerHostCanonical,
		},
		{
			have: headerUpgrade,
			want: headerUpgradeCanonical,
		},
		{
			have: headerConnection,
			want: headerConnectionCanonical,
		},
		{
			have: headerSecVersion,
			want: headerSecVersionCanonical,
		},
		{
			have: headerSecProtocol,
			want: headerSecProtocolCanonical,
		},
		{
			have: headerSecExtensions,
			want: headerSecExtensionsCanonical,
		},
		{
			have: headerSecKey,
			want: headerSecKeyCanonical,
		},
		{
			have: headerSecAccept,
			want: headerSecAcceptCanonical,
		},
	}

	for _, tc := range testCases {
		if have := textproto.CanonicalMIMEHeaderKey(tc.have); have != tc.want {
			t.Errorf("have %q want %q,", have, tc.want)
		}
	}
}

func BenchmarkParseHttpVersion(b *testing.B) {
	for _, c := range httpVersionCases {
		b.Run(string(c.in), func(b *testing.B) {
			for b.Loop() {
				_, _, _ = httpParseVersion(c.in)
			}
		})
	}
}

func BenchmarkHttpWriteUpgradeRequest(b *testing.B) {
	for _, test := range []struct {
		url        *url.URL
		protocols  []string
		extensions []httphead.Option
		headers    HandshakeHeaderFunc
		host       string
	}{
		{
			url: makeURL("ws://example.org"),
		},
		{
			url:  makeURL("ws://example.org"),
			host: "test-host",
		},
	} {
		bw := bufio.NewWriter(io.Discard)
		nonce := make([]byte, nonceSize)
		initNonce(nonce)

		var headers HandshakeHeader
		if test.headers != nil {
			headers = test.headers
		}

		b.ResetTimer()
		b.Run("", func(b *testing.B) {
			for b.Loop() {
				httpWriteUpgradeRequest(bw,
					test.url,
					nonce,
					test.protocols,
					test.extensions,
					headers,
					test.host,
				)
			}
		})
	}
}

func makeURL(s string) *url.URL {
	ret, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return ret
}
