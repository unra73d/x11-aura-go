package calc

import (
	"math/big"
	"testing"
)

func TestEval(t *testing.T) {
	for s, want := range map[string]string{
		"2+2*2": "6", "0.1+0,2": "0.3", "1/3*3": "1", "2(3+4)": "14", "(1+2)(3": "9", "-2^2": "-4", "2^-1": "0.5",
		"2^3^2": "512", "200+10%": "220", "200-10%": "180", "50%": "0.5", "200*10%": "20", "10%+5%": "0.15", "5!": "120",
		"1 000 000,5 × 2": "2 000 001", "12345,678": "12 345.678", "√2^2": "2", "√16+1": "5", "sin(30°)": "0.5", "sin π": "0", "cos 0": "1",
		"2π": "6.28318530717959", "ln e": "1", "log 1000": "3", "7 mod 3": "1", "-7 mod 3": "2", "2e3": "2000", "2e-3": "0.002",
		"ans/2": "21", "2^64": "18 446 744 073 709 551 616", "10^30": "1e30", "8 ÷ 2 − 1": "3", "4²": "16", "2*-3": "-6", "abs(-3)": "3",
		"round 2.5": "3", "floor(-1.5)": "-2", "1−1": "0", "27^(1/3)": "3", "acos 1": "0", "exp 1": "2.71828182845905",
	} {
		v, err := Eval(s, big.NewFloat(42))
		if err != nil {
			t.Errorf("%s: %v", s, err)
		} else if got := Format(v); got != want {
			t.Errorf("%s = %s, want %s", s, got, want)
		}
	}
	for s, want := range map[string]error{
		"": errSyntax, "2+": errSyntax, "2)": errSyntax, "1/0": errZero, "0^-1": errZero, "√-1": errNone, "ln 0": errNone, "tan(90°)": errNone,
		"9^9^9^9": errRange, "99999!": errRange, "1.5!": errNone, "hello": errSyntax, "1..2": errSyntax, "5 mod 0": errZero, "1e999999": errRange, "(-8)^0.5": errNone,
	} {
		if v, err := Eval(s, nil); err != want {
			t.Errorf("%q gives %v, %v and not %v", s, v, err, want)
		}
	}
}

func FuzzEval(f *testing.F) {
	for _, s := range []string{"2(3+4)%", "1 000,5e-3", "√sin 3!^2 mod 4", "ans°²"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 40 {
			return
		}
		if v, err := Eval(s, big.NewFloat(3)); err == nil {
			Format(v)
		}
	})
}
