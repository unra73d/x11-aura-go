package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

const (
	groupSettings = "settings"
	groupScreen   = "screen"
	groupSession  = "session"
)

// tool is one thing that a program may do. It needs full access unless it says basic.
type tool struct {
	name, help string
	basic      bool
	reads      bool   // changes nothing
	group      string // tools of one resource take turns; empty tools run at once
	args       []arg
	run        func(ctx context.Context, a args) (any, error)
}

// arg describes an argument, for the program and for the check of what it gives.
type arg struct {
	name, kind, help string // kind: string, integer, boolean or strings
	enum             []string
	low, high        int // of an integer, if high is not 0
	required         bool
}

type args map[string]any

func (a args) has(name string) bool    { _, ok := a[name]; return ok }
func (a args) text(name string) string { s, _ := a[name].(string); return s }
func (a args) yes(name string) bool    { b, _ := a[name].(bool); return b }
func (a args) num(name string) int     { n, _ := a[name].(float64); return int(n) }
func (a args) texts(name string) (list []string) {
	l, _ := a[name].([]any)
	for _, v := range l {
		s, _ := v.(string)
		list = append(list, s)
	}
	return list
}

// picture is a result that is an image.
type picture struct {
	png  []byte
	note string
}

func (t *tool) check(a args) error {
	for name := range a {
		if !slices.ContainsFunc(t.args, func(x arg) bool { return x.name == name }) {
			return fmt.Errorf("there is no argument %q", name)
		}
	}
	for _, x := range t.args {
		v, ok := a[x.name]
		if !ok {
			if x.required {
				return fmt.Errorf("%s is needed", x.name)
			}
			continue
		}
		good := false
		switch x.kind {
		case "string":
			s, is := v.(string)
			good = is && (x.enum == nil || slices.Contains(x.enum, s))
		case "integer":
			n, is := v.(float64)
			good = is && n == math.Trunc(n) && math.Abs(n) < 1<<31 && (x.high == 0 || n >= float64(x.low) && n <= float64(x.high))
		case "boolean":
			_, good = v.(bool)
		case "strings":
			l, is := v.([]any)
			good = is && !slices.ContainsFunc(l, func(e any) bool { _, s := e.(string); return !s })
		}
		if !good {
			what := x.kind
			if x.enum != nil {
				what = "one of " + strings.Join(x.enum, ", ")
			} else if x.high != 0 {
				what = fmt.Sprintf("from %d to %d", x.low, x.high)
			}
			return fmt.Errorf("%s must be %s", x.name, what)
		}
	}
	return nil
}

func (t *tool) schema() map[string]any {
	props, required := map[string]any{}, []string{}
	for _, x := range t.args {
		p := map[string]any{"type": x.kind}
		if x.kind == "strings" {
			p = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
		}
		if x.help != "" {
			p["description"] = x.help
		}
		if x.enum != nil {
			p["enum"] = x.enum
		}
		if x.high != 0 {
			p["minimum"], p["maximum"] = x.low, x.high
		}
		props[x.name] = p
		if x.required {
			required = append(required, x.name)
		}
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func (s *server) list() []map[string]any {
	full, list := s.access(), []map[string]any{}
	for _, t := range s.tools {
		if t.basic || full {
			list = append(list, map[string]any{"name": t.name, "description": t.help, "inputSchema": t.schema(),
				"annotations": map[string]any{"readOnlyHint": t.reads}})
		}
	}
	return list
}

type groupCall struct {
	ctx   context.Context
	run   func(context.Context, args) (any, error)
	a     args
	reply chan groupReply
}

type groupReply struct {
	v   any
	err error
}

// runTool gives a tool of a resource group to that group's worker, so one runs at a time without a lock.
func (s *server) runTool(ctx context.Context, t *tool, a args) (any, error) {
	if t.group == "" {
		return t.run(ctx, a)
	}
	ch := s.groups[t.group]
	if ch == nil {
		return nil, errors.New("the tool group is not running")
	}
	reply := make(chan groupReply, 1)
	req := groupCall{ctx: ctx, run: t.run, a: a, reply: reply}
	select {
	case ch <- req:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.groupCtx.Done():
		return nil, errors.New("the server is stopping")
	}
	select {
	case r := <-reply:
		return r.v, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.groupCtx.Done():
		return nil, errors.New("the server is stopping")
	}
}

// call is the only way to a tool, and so the place where access is checked.
func (s *server) call(ctx context.Context, name string, a args) map[string]any {
	fail := func(text string) map[string]any {
		return map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": text}}}
	}
	i := slices.IndexFunc(s.tools, func(t tool) bool { return t.name == name })
	if i < 0 {
		return fail("there is no tool " + name)
	}
	t := &s.tools[i]
	if !t.basic && !s.access() {
		return fail(name + " needs full access, which only the user can give")
	}
	if a == nil {
		a = args{}
	}
	if err := t.check(a); err != nil {
		return fail(err.Error())
	}
	v, err := s.runTool(ctx, t, a)
	if err != nil {
		return fail(err.Error())
	}
	var content []any
	switch v := v.(type) {
	case picture:
		content = []any{map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(v.png)},
			map[string]any{"type": "text", "text": v.note}}
	case string:
		content = []any{map[string]any{"type": "text", "text": v}}
	case nil:
		content = []any{map[string]any{"type": "text", "text": "Done."}}
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fail(err.Error())
		}
		content = []any{map[string]any{"type": "text", "text": string(b)}}
	}
	return map[string]any{"content": content}
}
