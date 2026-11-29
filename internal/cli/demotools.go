package cli

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/evida360/tack/tool"
)

const (
	clockDescription      = `Returns the current date and time in UTC and in Asia/Tehran.`                                                 // CP-SCR10-29
	calculatorDescription = `Evaluates an arithmetic expression with + - * / and parentheses over decimal numbers and returns the result.` // CP-SCR10-30
	textDivisionByZero    = `Error: division by zero`                                                                                      // CP-SCR10-31
	textInvalidExpression = `Error: invalid expression: %s`                                                                                // CP-SCR10-58
	timeLayout            = "2006-01-02 15:04:05"
	resultDecimals        = 10
)

var errDivisionByZero = errors.New("division by zero")

// demoTools returns the two demo tools of `tack chat` and `tack run`; now supplies the clock.
func demoTools(now func() time.Time) ([]tool.Tool, error) {
	clock, err := clockTool(now)
	if err != nil {
		return nil, err
	}
	calc, err := calculatorTool()
	if err != nil {
		return nil, err
	}
	return []tool.Tool{clock, calc}, nil
}

func clockTool(now func() time.Time) (tool.Tool, error) {
	return tool.New("clock", clockDescription,
		func(context.Context, struct{}, tool.Call) (tool.Result, error) {
			tehran, err := time.LoadLocation("Asia/Tehran")
			if err != nil {
				tehran = time.FixedZone("Asia/Tehran", 3*3600+1800) // no daylight saving since 2022
			}
			t := now()
			return tool.TextResult("UTC: " + t.UTC().Format(timeLayout) + "\nAsia/Tehran: " + t.In(tehran).Format(timeLayout)), nil
		},
		tool.WithAnnotations(tool.Annotations{ReadOnly: true, ConcurrencySafe: true}))
}

func calculatorTool() (tool.Tool, error) {
	type input struct {
		Expression string `json:"expression"`
	}
	return tool.New("calculator", calculatorDescription,
		func(_ context.Context, in input, _ tool.Call) (tool.Result, error) {
			out, err := evalExpression(in.Expression)
			switch {
			case errors.Is(err, errDivisionByZero):
				return tool.ErrorResult(textDivisionByZero), nil
			case err != nil:
				return tool.ErrorResult(fmt.Sprintf(textInvalidExpression, err)), nil
			}
			return tool.TextResult(out), nil
		},
		tool.WithAnnotations(tool.Annotations{ReadOnly: true, ConcurrencySafe: true}))
}

// evalExpression evaluates + - * / and parentheses over decimal numbers with exact arithmetic and
// formats the result with at most resultDecimals decimals.
func evalExpression(s string) (string, error) {
	p := &parser{src: s}
	v, err := p.expr()
	if err != nil {
		return "", err
	}
	p.skip()
	if p.pos < len(p.src) {
		return "", fmt.Errorf("unexpected %q at position %d", p.src[p.pos], p.pos+1)
	}
	out := v.FloatString(resultDecimals)
	if strings.Contains(out, ".") {
		out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	}
	if out == "-0" {
		out = "0"
	}
	return out, nil
}

// parser is a recursive-descent parser: expr = term {(+|-) term}; term = unary {(*|/) unary};
// unary = - unary | number | ( expr ).
type parser struct {
	src string
	pos int
}

func (p *parser) skip() {
	for p.pos < len(p.src) && p.src[p.pos] == ' ' {
		p.pos++
	}
}

func (p *parser) peek() byte {
	p.skip()
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *parser) expr() (*big.Rat, error) {
	v, err := p.term()
	for err == nil && (p.peek() == '+' || p.peek() == '-') {
		op := p.src[p.pos]
		p.pos++
		var r *big.Rat
		if r, err = p.term(); err != nil {
			break
		}
		if op == '+' {
			v.Add(v, r)
		} else {
			v.Sub(v, r)
		}
	}
	return v, err
}

func (p *parser) term() (*big.Rat, error) {
	v, err := p.unary()
	for err == nil && (p.peek() == '*' || p.peek() == '/') {
		op := p.src[p.pos]
		p.pos++
		var r *big.Rat
		if r, err = p.unary(); err != nil {
			break
		}
		switch {
		case op == '*':
			v.Mul(v, r)
		case r.Sign() == 0:
			return nil, errDivisionByZero
		default:
			v.Quo(v, r)
		}
	}
	return v, err
}

func (p *parser) unary() (*big.Rat, error) {
	switch c := p.peek(); {
	case c == '-':
		p.pos++
		v, err := p.unary()
		if err != nil {
			return nil, err
		}
		return v.Neg(v), nil
	case c == '(':
		p.pos++
		v, err := p.expr()
		if err != nil {
			return nil, err
		}
		if p.peek() != ')' {
			return nil, errors.New("missing closing parenthesis")
		}
		p.pos++
		return v, nil
	case c == 0:
		return nil, errors.New("unexpected end of input")
	case c >= '0' && c <= '9' || c == '.':
		start := p.pos
		for p.pos < len(p.src) && (p.src[p.pos] >= '0' && p.src[p.pos] <= '9' || p.src[p.pos] == '.') {
			p.pos++
		}
		lit := p.src[start:p.pos]
		v, ok := new(big.Rat).SetString(lit)
		if !ok || strings.Count(lit, ".") > 1 || lit == "." {
			return nil, fmt.Errorf("bad number %q", lit)
		}
		return v, nil
	default:
		return nil, fmt.Errorf("unexpected %q at position %d", c, p.pos+1)
	}
}
