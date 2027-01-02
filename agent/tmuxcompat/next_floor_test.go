package tmuxcompat

import "testing"

// printable drops the runes a status line cannot carry: control characters
// below space, DEL, and the C1 control range (0x80–0x9f) that a terminal
// answers a status query with when it has nothing to report — while
// keeping every printable rune, including the wide and accented ones.
func TestPrintableDropsControlAndC1Range(t *testing.T) {
	if got := printable("ok\x01\x7f\u0085\u009f!"); got != "ok!" {
		t.Errorf("printable(control run) = %q, want the control runes dropped", got)
	}
	if got := printable("héllo → ✓"); got != "héllo → ✓" {
		t.Errorf("printable(printable run) = %q, want it unchanged", got)
	}
	if got := printable(""); got != "" {
		t.Errorf("printable(\"\") = %q, want the empty string", got)
	}
}
