package application

import "testing"

func TestPrintedAmountPreservesPrecision(t *testing.T) {
	for input, want := range map[string]string{
		"0": "0,00", "250.000000": "250,00", "12345678901234.123456": "12.345.678.901.234,123456",
		"-1234.050000": "-1.234,05", "0.000001": "0,000001",
	} {
		if got := printedAmount(input); got != want {
			t.Errorf("%s: got %s want %s", input, got, want)
		}
	}
}
