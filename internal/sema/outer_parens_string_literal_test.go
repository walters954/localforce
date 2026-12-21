package sema

import "testing"

// A parenthesized operand that contains a string literal with a parenthesis
// is still one parenthesized expression. Before the fix, the '(' inside the
// literal unbalanced the scan, the && operand was not recognized as Boolean,
// and a Boolean local initialized from it was reported as Integer.
func TestTrimSemaOuterParensSkipsStringLiterals(t *testing.T) {
	cases := []struct {
		in    string
		inner string
		ok    bool
	}{
		{"(t.startsWith('(') || f(t))", "t.startsWith('(') || f(t)", true},
		{"(t.endsWith(')') || f(t))", "t.endsWith(')') || f(t)", true},
		{"(a) || (b)", "", false},
		{"('(')", "'('", true},
		{"(a + 'it''s (')", "a + 'it''s ('", true},
	}
	for _, c := range cases {
		inner, ok := trimSemaOuterParens(c.in)
		if ok != c.ok || inner != c.inner {
			t.Errorf("trimSemaOuterParens(%q) = %q, %t; want %q, %t", c.in, inner, ok, c.inner, c.ok)
		}
	}
}

func TestBooleanOperandWithParenthesisLiteralIsBoolean(t *testing.T) {
	scope := map[string]string{"d": "String", "t": "String"}
	expr := "d.length() >= 10 && (t.startsWith('(') || t.startsWith('+'))"
	if got := inferSemaArgTypeWithModel(expr, scope, nil); got != "Boolean" {
		t.Fatalf("inferSemaArgTypeWithModel(%q) = %q, want Boolean", expr, got)
	}
}
