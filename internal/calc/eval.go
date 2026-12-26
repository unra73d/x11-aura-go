package calc

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"unicode"
)

const (
	prec     = 256
	maxPower = 100000
	maxSize  = 1 << 20 // of the exponent, in bits
)

var (
	errSyntax = errors.New("not finished")
	errZero   = errors.New("division by zero")
	errRange  = errors.New("too large")
	errNone   = errors.New("no result")
)

var pi, _, _ = big.ParseFloat("3.14159265358979323846264338327950288419716939937510582097494459230781640628620899862803482534211706798", 10, prec, big.ToNearestEven)
var e, _, _ = big.ParseFloat("2.71828182845904523536028747135266249775724709369995957496696762772407663035354759457138217852516642743", 10, prec, big.ToNearestEven)

func number(v float64) *big.Float { return new(big.Float).SetPrec(prec).SetFloat64(v) }
func zero() *big.Float            { return new(big.Float).SetPrec(prec) }

// parser reads sums like people write them: 2(3+4), 200+10%, 1 000,5 × 3, √2, 5!, sin 30°.
type parser struct {
	s   []rune
	i   int
	ans *big.Float
}

// Eval computes a sum. A missing bracket at the end is no error. ans is the last result, or nil.
func Eval(s string, ans *big.Float) (v *big.Float, err error) {
	defer func() { // the calls below end with an error this way
		if r := recover(); r != nil {
			if known, ok := r.(error); ok && (known == errSyntax || known == errZero || known == errRange || known == errNone) {
				v, err = nil, known
			} else if _, ok := r.(big.ErrNaN); ok {
				v, err = nil, errNone
			} else {
				panic(r)
			}
		}
	}()
	p := &parser{s: []rune(strings.ToLower(s)), ans: ans}
	v, _ = p.sum()
	if p.peek() != 0 {
		return nil, errSyntax
	}
	return v, nil
}

func (p *parser) peek() rune {
	for p.i < len(p.s) && unicode.IsSpace(p.s[p.i]) {
		p.i++
	}
	if p.i == len(p.s) {
		return 0
	}
	return p.s[p.i]
}

func (p *parser) take(any string) bool {
	if c := p.peek(); c != 0 && strings.ContainsRune(any, c) {
		p.i++
		return true
	}
	return false
}

func check(v *big.Float) *big.Float {
	if v.IsInf() || v.MantExp(nil) > maxSize {
		panic(errRange)
	}
	return v
}

// sum also tells whether all of it is one percentage.
func (p *parser) sum() (*big.Float, bool) {
	v, percent := p.product()
	for {
		minus := false
		switch {
		case p.take("+"):
		case p.take("-−–"):
			minus = true
		default:
			return v, percent
		}
		w, part := p.product()
		if part && !percent { // 200 + 10% is 220
			w = zero().Mul(v, w)
		}
		percent = percent && part
		if minus {
			v = zero().Sub(v, w)
		} else {
			v = check(zero().Add(v, w))
		}
	}
}

func (p *parser) product() (*big.Float, bool) {
	v, percent := p.sign()
	for {
		c := p.peek()
		switch {
		case p.take("*×·"):
			w, _ := p.sign()
			v = check(zero().Mul(v, w))
		case p.take("/÷:"):
			w, _ := p.sign()
			if w.Sign() == 0 {
				panic(errZero)
			}
			v = check(zero().Quo(v, w))
		case c == '(' || c == '√' || unicode.IsLetter(c): // 2(3+4), 2π
			if p.word("mod") {
				w, _ := p.sign()
				if w.Sign() == 0 {
					panic(errZero)
				}
				q := floor(zero().Quo(v, w))
				v = zero().Sub(v, q.Mul(q, w))
				break
			}
			w, _ := p.power()
			v = check(zero().Mul(v, w))
		default:
			return v, percent
		}
		percent = false
	}
}

func (p *parser) sign() (*big.Float, bool) {
	if p.take("-−–") {
		v, percent := p.sign()
		return zero().Neg(v), percent
	}
	if p.take("+") {
		return p.sign()
	}
	return p.power()
}

func (p *parser) power() (*big.Float, bool) {
	v, percent := p.after()
	if p.take("^") {
		w, _ := p.sign()
		return power(v, w), false
	}
	return v, percent
}

// after reads what stands behind a value.
func (p *parser) after() (*big.Float, bool) {
	v, percent := p.value(), false
	for {
		switch {
		case p.take("%"):
			v, percent = zero().Quo(v, number(100)), true
		case p.take("!"):
			v = factorial(v)
		case p.take("°"):
			v = zero().Mul(v, zero().Quo(pi, number(180)))
		case p.take("²"):
			v = power(v, number(2))
		case p.take("³"):
			v = power(v, number(3))
		default:
			return v, percent
		}
	}
}

// argument is what a function gets without brackets.
func (p *parser) argument() *big.Float {
	if c := p.peek(); c == '-' || c == '−' {
		v, _ := p.sign()
		return v
	}
	v, _ := p.power()
	return v
}

func (p *parser) word(s string) bool {
	p.peek()
	r := []rune(s)
	if p.i+len(r) > len(p.s) || string(p.s[p.i:p.i+len(r)]) != s {
		return false
	}
	p.i += len(r)
	return true
}

func (p *parser) value() *big.Float {
	c := p.peek()
	switch {
	case unicode.IsDigit(c) || c == '.' || c == ',':
		return p.number()
	case p.take("("):
		v, _ := p.sum()
		if !p.take(")") && p.peek() != 0 {
			panic(errSyntax)
		}
		return v
	case p.take("√"):
		return zero().Sqrt(p.argument())
	case p.word("ans"):
		if p.ans == nil {
			panic(errSyntax)
		}
		return zero().Set(p.ans)
	case p.word("pi"), p.word("π"):
		return zero().Set(pi)
	}
	for _, f := range functions {
		if p.word(f.name) {
			return f.do(p.argument())
		}
	}
	if p.word("e") {
		return zero().Set(e)
	}
	panic(errSyntax)
}

// number accepts both kinds of decimal points, and spaces between groups of three digits.
func (p *parser) number() *big.Float {
	digit := func(i int) bool { return i < len(p.s) && p.s[i] >= '0' && p.s[i] <= '9' }
	var b strings.Builder
	point := false
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case digit(p.i):
			b.WriteRune(c)
		case (c == '.' || c == ',') && !point:
			point = true
			b.WriteByte('.')
		case unicode.IsSpace(c) && !point && b.Len() > 0 && digit(p.i+1) && digit(p.i+2) && digit(p.i+3) && !digit(p.i+4):
		case c == 'e' && (digit(p.i+1) || p.i+1 < len(p.s) && p.s[p.i+1] == '-' && digit(p.i+2)):
			b.WriteByte('e')
			if p.i++; p.s[p.i] == '-' {
				b.WriteByte('-')
				p.i++
			}
			n := p.i
			for digit(p.i) {
				b.WriteRune(p.s[p.i])
				p.i++
			}
			if p.i-n > 5 {
				panic(errRange)
			}
			return parse(b.String())
		default:
			return parse(b.String())
		}
		p.i++
	}
	return parse(b.String())
}

func parse(s string) *big.Float {
	v, _, err := big.ParseFloat(s, 10, prec, big.ToNearestEven)
	if err != nil {
		panic(errSyntax)
	}
	return check(v)
}

func floor(v *big.Float) *big.Float {
	i, _ := v.Int(nil)
	f := zero().SetInt(i)
	if f.Cmp(v) > 0 {
		f.Sub(f, number(1))
	}
	return f
}

func power(v, w *big.Float) *big.Float {
	if n, acc := w.Int64(); acc == big.Exact && w.IsInt() && n >= -maxPower && n <= maxPower {
		if v.Sign() == 0 && n < 0 {
			panic(errZero)
		}
		r, b := number(1), zero().Set(v)
		for k := max(n, -n); k > 0; k >>= 1 {
			if k&1 == 1 {
				r = check(r.Mul(r, b))
			}
			if k > 1 {
				b = check(b.Mul(b, b))
			}
		}
		if n < 0 {
			r.Quo(number(1), r)
		}
		return r
	}
	return simple(math.Pow)(v, w)
}

func factorial(v *big.Float) *big.Float {
	n, _ := v.Int64()
	if !v.IsInt() || n < 0 {
		panic(errNone)
	}
	if n > 20000 {
		panic(errRange)
	}
	r := number(1)
	for i := int64(2); i <= n; i++ {
		r = check(r.Mul(r, number(float64(i))))
	}
	return r
}

// simple computes with the usual precision.
func simple(f func(a, b float64) float64) func(a, b *big.Float) *big.Float {
	return func(a, b *big.Float) *big.Float {
		x, _ := a.Float64()
		y, _ := b.Float64()
		v := f(x, y)
		switch {
		case math.IsNaN(v):
			panic(errNone)
		case math.IsInf(v, 0):
			panic(errRange)
		}
		// The last digits are noise: sin π must be 0, and not 1.2e-16.
		if r := math.Round(v*1e14) / 1e14; math.Abs(v) < 10 && math.Abs(r-v) < 1e-15 {
			v = r
		}
		return number(v)
	}
}

func one(f func(float64) float64) func(*big.Float) *big.Float {
	g := simple(func(a, _ float64) float64 { return f(a) })
	return func(v *big.Float) *big.Float { return g(v, zero()) }
}

// functions has the longer names first, where one begins like another.
var functions = []struct {
	name string
	do   func(*big.Float) *big.Float
}{
	{"sqrt", func(v *big.Float) *big.Float { return zero().Sqrt(v) }},
	{"abs", func(v *big.Float) *big.Float { return zero().Abs(v) }},
	{"floor", floor},
	{"ceil", func(v *big.Float) *big.Float { return zero().Neg(floor(zero().Neg(v))) }},
	{"round", func(v *big.Float) *big.Float { return floor(zero().Add(v, number(.5))) }},
	{"asin", one(math.Asin)}, {"acos", one(math.Acos)}, {"atan", one(math.Atan)},
	{"sin", one(math.Sin)}, {"cos", one(math.Cos)},
	{"tan", func(v *big.Float) *big.Float {
		x, _ := v.Float64()
		if math.Abs(math.Cos(x)) < 1e-15 {
			panic(errNone)
		}
		return one(math.Tan)(v)
	}},
	{"ln", logarithm(math.Log)}, {"log", logarithm(math.Log10)}, {"lg", logarithm(math.Log10)},
	{"exp", one(math.Exp)},
}

func logarithm(f func(float64) float64) func(*big.Float) *big.Float {
	return func(v *big.Float) *big.Float {
		if v.Sign() <= 0 {
			panic(errNone)
		}
		return one(f)(v)
	}
}

// Format writes a result: whole numbers in full, others with 15 digits.
func Format(v *big.Float) string {
	s := v.Text('g', 15)
	if v.IsInt() && v.MantExp(nil) < 80 {
		s = v.Text('f', 0)
	}
	if s == "-0" {
		return "0"
	}
	if strings.Contains(s, "e") {
		return strings.Replace(s, "e+", "e", 1)
	}
	whole, rest, point := strings.Cut(s, ".")
	sign := ""
	if n, ok := strings.CutPrefix(whole, "-"); ok {
		sign, whole = "-", n
	}
	if len(whole) > 4 {
		for i := len(whole) - 3; i > 0; i -= 3 {
			whole = whole[:i] + " " + whole[i:]
		}
	}
	if point {
		whole += "." + rest
	}
	return sign + whole
}
