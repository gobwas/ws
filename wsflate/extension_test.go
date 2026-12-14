package wsflate

import (
	"testing"
)

func TestExtensionNegotiateWindowBits(t *testing.T) {
	for _, test := range []struct {
		name   string
		offer  Parameters
		want   Parameters
		accept bool
	}{
		{
			name: "server bits above the offer",
			offer: Parameters{
				ServerMaxWindowBits: 12,
			},
			want: Parameters{
				ServerMaxWindowBits: 15,
			},
			accept: false,
		},
		{
			name: "server bits below the offer",
			offer: Parameters{
				ServerMaxWindowBits: 12,
			},
			want: Parameters{
				ServerMaxWindowBits: 10,
			},
			accept: true,
		},
		{
			name: "server bits equal to the offer",
			offer: Parameters{
				ServerMaxWindowBits: 12,
			},
			want: Parameters{
				ServerMaxWindowBits: 12,
			},
			accept: true,
		},
		{
			name: "server bits offered but not wanted",
			offer: Parameters{
				ServerMaxWindowBits: 12,
			},
			want:   Parameters{},
			accept: false,
		},
		{
			name:  "server bits wanted but not offered",
			offer: Parameters{},
			want: Parameters{
				ServerMaxWindowBits: 15,
			},
			accept: false,
		},
		{
			name: "client bits below a bare offer",
			offer: Parameters{
				ClientMaxWindowBits: 1,
			},
			want: Parameters{
				ClientMaxWindowBits: 12,
			},
			accept: true,
		},
		{
			name: "client bits below the offer",
			offer: Parameters{
				ClientMaxWindowBits: 12,
			},
			want: Parameters{
				ClientMaxWindowBits: 10,
			},
			accept: true,
		},
		{
			name: "client bits above the offer",
			offer: Parameters{
				ClientMaxWindowBits: 12,
			},
			want: Parameters{
				ClientMaxWindowBits: 15,
			},
			accept: false,
		},
		{
			name: "client bits offered but not wanted",
			offer: Parameters{
				ClientMaxWindowBits: 12,
			},
			want:   Parameters{},
			accept: true,
		},
		{
			name:  "client bits wanted but not offered",
			offer: Parameters{},
			want: Parameters{
				ClientMaxWindowBits: 12,
			},
			accept: false,
		},
		{
			name: "bare client bits wanted in the response",
			offer: Parameters{
				ClientMaxWindowBits: 1,
			},
			want: Parameters{
				ClientMaxWindowBits: 1,
			},
			accept: false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := Extension{
				Parameters: test.want,
			}
			accept, err := e.Negotiate(test.offer.Option())
			if err != nil {
				t.Fatalf(
					"Negotiate() error = %v; want nil",
					err,
				)
			}
			if _, accepted := e.Accepted(); accepted != test.accept {
				t.Fatalf(
					"Negotiate() accepted = %t; want %t",
					accepted,
					test.accept,
				)
			}
			if !test.accept {
				if accept.Size() != 0 {
					t.Fatalf(
						"Negotiate() accept size = %d; want 0",
						accept.Size(),
					)
				}
				return
			}
			var got Parameters
			if err := got.Parse(accept); err != nil {
				t.Fatalf(
					"Parse(accept) error = %v; want nil",
					err,
				)
			}
			if got != test.want {
				t.Fatalf(
					"Negotiate() accept = %+v; want %+v",
					got,
					test.want,
				)
			}
		})
	}
}
