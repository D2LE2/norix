package api

import (
	"maps"
	"testing"
)

func TestCommandTrace(t *testing.T) {
	const given = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	for name, test := range map[string]struct {
		env   map[string]string
		given string
		want  map[string]string
	}{
		"of who runs it":          {nil, given, map[string]string{"TRACEPARENT": given}},
		"the variable goes first": {map[string]string{"TRACEPARENT": "mine"}, given, map[string]string{"TRACEPARENT": "mine"}},
		"not a trace":             {map[string]string{"A": "b"}, given + "\nLD_PRELOAD=x", map[string]string{"A": "b"}},
		"without one":             {nil, "", nil},
	} {
		if got := withTrace(test.env, test.given); !maps.Equal(got, test.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	env := map[string]string{"A": "b"}
	if withTrace(env, given); len(env) != 1 {
		t.Errorf("the variables of the request changed: %v", env)
	}
}
