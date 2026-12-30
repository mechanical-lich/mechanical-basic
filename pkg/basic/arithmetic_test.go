package basic

import "testing"

// Whole-number operands take a shortcut past the float and string handling.
// These pin down that every operand pairing still gives the documented result.
func TestArithmeticOperandTypes(t *testing.T) {
	for code, want := range map[string]any{
		"7 + 2":     9,
		"7 + 2.0":   9.0,
		"7 + \"a\"": "7a",
		"\"a\" + 7": "a7",
		"7 - 9":     -2,
		"7 - 0.5":   6.5,
		"7 * 2":     14,
		"7 * 0.5":   3.5,
		"-7 / 2":    -3,
		"7 / 2.0":   3.5,
		"-7 mod 3":  -1,
		"7.5 mod 2": 1.5,
		"2 < 10":    true,
		"2 < 10.5":  true,
		"10 >= 10":  true,
		// As text, "10" sorts before "2".
		"\"10\" < 2": true,
		// These differ by one but are the same float64.
		"9007199254740993 > 9007199254740992":  true,
		"9007199254740993 <= 9007199254740992": false,
	} {
		expect(t, "print "+code, want)
	}

	for code, want := range map[string]string{
		"1 / 0":       "division by zero",
		"1 / 0.0":     "division by zero",
		"1 mod 0":     "division by zero",
		"1.5 mod 0":   "division by zero",
		"1 + true":    "cannot add int and bool",
		"1 - \"a\"":   "cannot subtract string from int",
		"1 * true":    "cannot multiply int and bool",
		"true / 1":    "cannot divide bool by int",
		"1 mod \"a\"": "cannot take int MOD string",
	} {
		expect(t, "try\n print "+code+"\ncatch e\n print e\nend try", want)
	}
}
