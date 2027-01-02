package toolapprove

import (
	"bytes"
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

// Next-floor residue for the toolapprove package (crux#595): IsLocalWrite's
// miss arm, charge's over-budget arm, and the shell-reader arms below.

func TestIsLocalWriteRefusesANonEditorTool(t *testing.T) {
	for _, tool := range []string{"Read", "Grep", "bash", "", "web_search"} {
		if IsLocalWrite(tool) {
			t.Errorf("IsLocalWrite(%q) = true, want false", tool)
		}
	}
	// The name is normalized before the match, so a padded editor still
	// answers true — the contrast that makes the misses above meaningful.
	if !IsLocalWrite("  Write ") {
		t.Error("IsLocalWrite must trim and lowercase its input")
	}
}

// charge spends the shell-work budget: once a call pushes it negative the
// analysis is over budget and every later charge reports it.
func TestChargeFlagsTheOverBoundBudget(t *testing.T) {
	a := &rmAnalysis{budget: 4}
	if !a.charge(3) {
		t.Fatal("3 of 4 bytes must leave budget")
	}
	if a.charge(2) {
		t.Fatal("5 of 4 bytes must be over bound")
	}
	if !a.overBound {
		t.Fatal("the over-bound flag must latch once the budget goes negative")
	}
	if a.charge(0) {
		t.Fatal("a spent budget stays over bound even for a zero charge")
	}
}

// litUnits spells s as unquoted literal shell units, the shape the lexer
// hands the brace reader.
func litUnits(s string) []shUnit {
	w := make([]shUnit, len(s))
	for i := 0; i < len(s); i++ {
		w[i] = shUnit{c: s[i], kind: uLit}
	}
	return w
}

// braceWords renders braceSequence's output the way a comparison needs it:
// every word of a {x..y} body is quoted units.
func braceWords(t *testing.T, ws [][]shUnit) []string {
	t.Helper()
	out := make([]string, len(ws))
	for i, w := range ws {
		s, ok := literalWord(w)
		if !ok {
			t.Fatalf("brace word %d is not literal: %#v", i, w)
		}
		out[i] = s
	}
	return out
}

// braceSequence's arms beyond the plain ascending run: a descending span, a
// negative increment, zero-padded widths (with and without a sign) and the
// letter form.
func TestBraceSequenceWords(t *testing.T) {
	for _, c := range []struct {
		body string
		want []string
	}{
		{"3..1", []string{"3", "2", "1"}},
		{"5..1..-2", []string{"5", "3", "1"}},
		{"01..03", []string{"01", "02", "03"}},
		{"08..12", []string{"08", "09", "10", "11", "12"}},
		{"-008..-006", []string{"-008", "-007", "-006"}},
		{"a..c", []string{"a", "b", "c"}},
	} {
		a := &rmAnalysis{budget: 1 << 16}
		got := braceWords(t, a.braceSequence(litUnits(c.body)))
		if a.overBound {
			t.Fatalf("braceSequence(%q) went over bound", c.body)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("braceSequence(%q) = %q, want %q", c.body, got, c.want)
		}
	}
}

// parseBraceSequence's refusal arms: an expansion in the body, a quoted body,
// the wrong number of .. fields, a non-numeric increment, and a body that is
// neither numeric nor a single-letter pair.
func TestParseBraceSequenceRefusals(t *testing.T) {
	quoted := func(s string) []shUnit {
		w := make([]shUnit, len(s))
		for i := 0; i < len(s); i++ {
			w[i] = shUnit{c: s[i], kind: uQuoted}
		}
		return w
	}
	withParam := append(litUnits("a.."), shUnit{c: shParamHome, kind: uParam})
	for _, c := range []struct {
		body []shUnit
		ok   bool
	}{
		{litUnits("1..5"), true},
		{litUnits("1..9..2"), true},
		{litUnits("a..c"), true},
		{litUnits("a"), false},
		{litUnits("1..2..3..4"), false},
		{litUnits("1..5..x"), false},
		{litUnits("a1..b2"), false},
		{withParam, false},
		{quoted("1..5"), false},
	} {
		if _, _, _, ok := parseBraceSequence(c.body); ok != c.ok {
			t.Errorf("parseBraceSequence(%#v) ok = %v, want %v", c.body, ok, c.ok)
		}
	}
}

// findBraceExpression's skip of a brace group that has neither commas nor a
// valid {x..y} body: {a} stays literal instead of expanding.
func TestAnalyzeRmSkipsNonSequenceBraceGroup(t *testing.T) {
	if d, ob := analyzeRmCommand(`rm -rf {a}b`); d || ob {
		t.Errorf("analyzeRmCommand({a}b) = (%v, %v), want (false, false)", d, ob)
	}
}

// doubleQuoted's escape arms: every special that may be backslash-escaped
// inside "…" ($ ` " \) plus the line continuation, which escapes nothing.
func TestDoubleQuotedEscapeArms(t *testing.T) {
	for _, cmd := range []string{
		`rm -rf "\$HOME"`,
		`rm -rf "\""`,
		"rm -rf \"\\`\"",
		`rm -rf "\\"`,
		"rm -rf \"a\\\nb\"",
	} {
		if d, ob := analyzeRmCommand(cmd); d || ob {
			t.Errorf("analyzeRmCommand(%q) = (%v, %v), want (false, false)", cmd, d, ob)
		}
	}
}

// ansiC's decode arms: octal and hex escapes that build the byte they name,
// \c control escapes, an escape with no digits, an unknown escape, and an
// unterminated $'…'.
func TestAnsiCEscapeArms(t *testing.T) {
	for _, c := range []struct {
		cmd         string
		destructive bool
	}{
		{`rm -rf $'\57'`, true},  // octal 0o57 = /
		{`rm -rf $'\x2f'`, true}, // hex 2f = /
		{`rm -rf $'\ca'`, false}, // control-A, not a path byte
		{`rm -rf $'\c'`, false},  // \c at the very end escapes nothing
		{`rm -rf $'\xZ'`, false}, // hex escape with no hex digits
		{`rm -rf $'\q'`, false},  // unknown escape stays literal
		{`rm -rf $'abc`, false},  // unterminated
	} {
		if d, ob := analyzeRmCommand(c.cmd); d != c.destructive || ob {
			t.Errorf("analyzeRmCommand(%q) = (%v, %v), want (%v, false)",
				c.cmd, d, ob, c.destructive)
		}
	}
}

// closeParen's nesting and unterminated arms: a '(' inside the substitution
// raises the depth so its ')' does not close, and a body with no closing ')'
// runs to the end of the input.
func TestCloseParenNestingAndUnclosed(t *testing.T) {
	for _, c := range []struct {
		src  string
		want int
	}{
		{`a)b`, 1},
		{`(a)`, 3},
		{`'a)b'`, 5},
		{`abc`, 3},
	} {
		if got := closeParen(c.src, 0); got != c.want {
			t.Errorf("closeParen(%q) = %d, want %d", c.src, got, c.want)
		}
	}
}

// Match's fail-closed arm: a rule whose evaluation errors at runtime (an out
// of range index on the request's labels) is a no-match with a warning, and
// the next rule in priority order still decides the request.
func TestRuleMatchTreatsEvalErrorAsNoMatch(t *testing.T) {
	var buf bytes.Buffer
	eng, err := CompileRules([]Rule{
		{
			Name:     "out-of-range",
			Expr:     `request.labels[3] == "x"`,
			Action:   RuleActionOperatorApprove,
			Priority: 10,
		},
		{
			Name:   "fallback",
			Expr:   `request.tool == "bash"`,
			Action: RuleActionAutoApprove,
		},
	}, slog.New(slog.NewTextHandler(&buf, nil)))
	if err != nil {
		t.Fatalf("CompileRules: %v", err)
	}
	m, ok := eng.Match(Request{Tool: ToolRequest{Tool: "bash"}}, 3)
	if !ok || m.Name != "fallback" {
		t.Fatalf("Match fell through to %q (ok=%v), want the fallback rule", m.Name, ok)
	}
	if !strings.Contains(buf.String(), "no-match") {
		t.Errorf("the failed rule warned nothing; log = %q", buf.String())
	}
}
