//go:build unix

package coding

import "github.com/evida360/tack/tool"

// Pack is the complete coding tool set.
type Pack struct {
	tools  []tool.Tool
	shells *Shells
}

// NewPack builds Read, Write, Edit, Glob, Grep, Bash, BashOutput and KillShell on one Options, so
// that the file tools share one read tracker. onExit (may be nil) is called when a background
// command ends on its own. The caller must Close the pack.
func NewPack(opts Options, onExit func(id string, exitCode int)) (*Pack, error) {
	o, err := opts.withDefaults() // fixes one Tracker for every tool
	if err != nil {
		return nil, err
	}
	shells, err := NewShells(o, onExit)
	if err != nil {
		return nil, err
	}
	p := &Pack{shells: shells}
	for _, mk := range []func(Options) (tool.Tool, error){NewRead, NewWrite, NewEdit, NewGlob, NewGrep} {
		t, err := mk(o)
		if err != nil {
			_ = shells.Close()
			return nil, err
		}
		p.tools = append(p.tools, t)
	}
	p.tools = append(p.tools, shells.Bash(), shells.Output(), shells.Kill())
	return p, nil
}

// Tools returns Read, Write, Edit, Glob, Grep, Bash, BashOutput and KillShell, in this order.
func (p *Pack) Tools() []tool.Tool { return append([]tool.Tool(nil), p.tools...) }

// Close stops the background shells.
func (p *Pack) Close() error { return p.shells.Close() }
