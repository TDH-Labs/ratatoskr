package network

import "testing"

// Each want is the exact output of Python's
// json.dumps(v, sort_keys=True, separators=(',', ':')) — verified against
// CPython. These lock the byte-for-byte parity the roster signature depends on.
// Inputs use Go rune escapes; wants use \\u so they hold the literal backslash-u
// bytes Python emits.
func TestCanonicalMatchesPython(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{map[string]any{"x": "a/b"}, "{\"x\":\"a/b\"}"}, // slash NOT escaped
		{map[string]any{"x": "tab\tnl\nq\"bs\\"}, "{\"x\":\"tab\\tnl\\nq\\\"bs\\\\\"}"},
		{map[string]any{"x": ""}, "{\"x\":\"\"}"},
		{map[string]any{"x": "~"}, "{\"x\":\"~\"}"},                           // 0x7e printable
		{map[string]any{"x": "\x7f"}, "{\"x\":\"\\u007f\"}"},                  // 0x7f DEL escaped
		{map[string]any{"x": "\x01"}, "{\"x\":\"\\u0001\"}"},                  // C0 control
		{map[string]any{"x": "é"}, "{\"x\":\"\\u00e9\"}"},                     // Latin-1 é
		{map[string]any{"x": "☕"}, "{\"x\":\"\\u2615\"}"},                     // BMP ☕
		{map[string]any{"x": "\U0001D11E"}, "{\"x\":\"\\ud834\\udd1e\"}"},     // surrogate pair
		{map[string]any{"b": 2, "a": 1, "Z": 3}, "{\"Z\":3,\"a\":1,\"b\":2}"}, // code-point key sort
		{map[string]any{"n": float64(5)}, "{\"n\":5}"},                        // integral float → int
		{map[string]any{"t": true, "f": false, "z": nil}, "{\"f\":false,\"t\":true,\"z\":null}"},
		{[]any{3, 2, 1}, "[3,2,1]"}, // arrays keep order
	}
	for _, c := range cases {
		got, err := canonical(c.in)
		if err != nil {
			t.Fatalf("canonical(%v): %v", c.in, err)
		}
		if string(got) != c.want {
			t.Errorf("canonical(%v) = %s, want %s", c.in, got, c.want)
		}
	}
}
