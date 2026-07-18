package network

import "strings"

func role(s map[string]any) string {
	if r := mstr(s, "role"); r != "" {
		return r
	}
	return RoleNone
}

func members(s map[string]any) []any { return toList(s["members"]) }

func mstr(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return s
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func toList(v any) []any {
	l, _ := v.([]any)
	return l
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	}
	return 0
}

// dropByNodeKey returns xs without any element whose "node_key" equals nodeKey.
func dropByNodeKey(xs []any, nodeKey string) []any {
	out := []any{}
	for _, x := range xs {
		if mstr(asMap(x), "node_key") != nodeKey {
			out = append(out, x)
		}
	}
	return out
}

// orEmpty returns v as a list, or an empty list if it isn't one.
func orEmpty(v any) any {
	if l := toList(v); l != nil {
		return l
	}
	return []any{}
}

func boolOr(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func toLower(s string) string             { return strings.ToLower(s) }
func join(xs []string, sep string) string { return strings.Join(xs, sep) }
