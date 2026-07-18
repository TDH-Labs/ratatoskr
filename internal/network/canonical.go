package network

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// canonical serializes v to the exact bytes Python produces with
//
//	json.dumps(v, sort_keys=True, separators=(',', ':'))  # ensure_ascii=True
//
// i.e. lexicographically sorted object keys, no whitespace, and every
// non-ASCII rune escaped as \uXXXX. This is the byte stream the network key
// signs, so it MUST match Python's exactly — a roster signed by the Python
// backend has to verify in Go and vice-versa.
func canonical(v any) ([]byte, error) {
	var b strings.Builder
	if err := encodeCanonical(&b, v); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func encodeCanonical(b *strings.Builder, v any) error {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		encodeCanonicalString(b, x)
	case int:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		encodeCanonicalNumber(b, x)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := encodeCanonical(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys) // byte order == Unicode code-point order (matches Python)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			encodeCanonicalString(b, k)
			b.WriteByte(':')
			if err := encodeCanonical(b, x[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("canonical: unsupported type %T", v)
	}
	return nil
}

// encodeCanonicalNumber renders integral float64 as an integer (JSON loads
// "5" as a float64 in Go but as int in Python, and Python re-emits "5"); a
// genuine fractional value falls back to the shortest round-trip form.
func encodeCanonicalNumber(b *strings.Builder, f float64) {
	if f == float64(int64(f)) {
		b.WriteString(strconv.FormatInt(int64(f), 10))
		return
	}
	b.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
}

// encodeCanonicalString escapes s exactly as Python's json with ensure_ascii:
// the standard short escapes, \u00xx for other C0 controls, the raw byte for
// printable ASCII (0x20–0x7f, so '/', '<', '>', '&', DEL are NOT escaped), and
// \uXXXX (surrogate pair above the BMP) for every rune >= 0x80.
func encodeCanonicalString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			switch {
			case r < 0x20:
				fmt.Fprintf(b, `\u%04x`, r)
			case r < 0x7f:
				// Printable ASCII 0x20–0x7e is emitted literally; Python's
				// ensure_ascii escapes 0x7f (DEL) and everything above.
				b.WriteRune(r)
			case r <= 0xFFFF:
				fmt.Fprintf(b, `\u%04x`, r)
			default:
				// Encode as a UTF-16 surrogate pair, like Python.
				r -= 0x10000
				hi := 0xD800 + (r >> 10)
				lo := 0xDC00 + (r & 0x3FF)
				fmt.Fprintf(b, `\u%04x\u%04x`, hi, lo)
			}
		}
	}
	b.WriteByte('"')
}
