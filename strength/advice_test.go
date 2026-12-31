package strength

import (
	"strings"
	"testing"
)

func TestNamed(t *testing.T) {
	for name, want := range map[string]string{
		"PLA": "PLA", "pla": "PLA", "TPU": "TPU 95A", "tpu-95a": "TPU 95A", "TPU95": "TPU 95A", "resin": "Tough resin", "nylon": "Nylon",
		"TPU 85A": "", "": "", "a": "", "PCTG": "",
	} {
		m, ok := Named(name)
		if m.Name != want || ok != (want != "") {
			t.Errorf("Named(%q) = %q %v, want %q", name, m.Name, ok, want)
		}
	}
}

// The numbers are arithmetic on the table: TPU is 3427/67 = 51 times as
// flexible as PLA, and bending stiffness goes with the cube of thickness,
// 3.7 cubed being 51.
func TestAdvice(t *testing.T) {
	tpu := strings.Join(TPU95.Advice(), "\n")
	for _, want := range []string{"51 times as flexible", "3.7 times the thickness", "27% of its strength", "25% at its root, against 2%", "without supports", "coupon"} {
		if !strings.Contains(tpu, want) {
			t.Errorf("TPU's advice does not say %q:\n%s", want, tpu)
		}
	}
	for _, line := range PLA.Advice() {
		if strings.Contains(line, "against") || strings.Contains(line, "PLA") {
			t.Errorf("PLA compared with itself: %s", line)
		}
	}
	if !strings.Contains(strings.Join(ABS.Advice(), "\n"), "only 1% at its root") {
		t.Errorf("ABS: %q", ABS.Advice())
	}
}
