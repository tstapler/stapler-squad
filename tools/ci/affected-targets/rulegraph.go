package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// ruleGraph holds the main repository's rules and who reads each label. It comes from one query over //...:all,
// which loads only our own packages; `rdeps(//..., x)` also loads every external dependency (minutes on a cold CI
// runner). No external rule depends on ours, so the reverse closure is the same.
type ruleGraph struct {
	kinds     map[string]string   // rule label -> rule class
	manual    map[string]bool     // rules tagged manual, which //... skips
	outputs   map[string][]string // rule label -> generated file labels
	consumers map[string][]string // label -> rules that list it as an input
	packages  map[string][]string // "//pkg" -> rule labels
}

type queryProto struct {
	Rule *struct {
		Name       string
		RuleClass  string
		RuleInput  []string
		RuleOutput []string
		Attribute  []struct {
			Name            string
			StringListValue []string
		}
	}
}

// parseRuleGraph reads `bazel query --output=streamed_jsonproto`.
func parseRuleGraph(raw []byte) (*ruleGraph, error) {
	g := &ruleGraph{
		kinds: map[string]string{}, manual: map[string]bool{}, outputs: map[string][]string{},
		consumers: map[string][]string{}, packages: map[string][]string{},
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var t queryProto
		if err := dec.Decode(&t); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("parse query output: %w", err)
		}
		r := t.Rule
		if r == nil {
			continue
		}
		g.kinds[r.Name] = r.RuleClass
		g.outputs[r.Name] = r.RuleOutput
		pkg, _, _ := strings.Cut(r.Name, ":")
		g.packages[pkg] = append(g.packages[pkg], r.Name)
		for _, in := range r.RuleInput {
			g.consumers[in] = append(g.consumers[in], r.Name)
		}
		for _, a := range r.Attribute {
			if a.Name == "tags" {
				for _, tag := range a.StringListValue {
					g.manual[r.Name] = g.manual[r.Name] || tag == "manual"
				}
			}
		}
	}
	if len(g.kinds) == 0 {
		return nil, fmt.Errorf("query returned no rules")
	}
	return g, nil
}

// known reports whether a label is a rule or something a rule reads or writes.
func (g *ruleGraph) known(label string) bool {
	if _, ok := g.kinds[label]; ok {
		return true
	}
	if len(g.consumers[label]) > 0 {
		return true
	}
	pkg, name, _ := strings.Cut(label, ":")
	for _, r := range g.packages[pkg] {
		for _, o := range g.outputs[r] {
			if o == pkg+":"+name {
				return true
			}
		}
	}
	return false
}

// dependents returns every non-manual rule that transitively depends on the seeds, the seeds that are rules
// included. A seed is a label or "//pkg:all". A manual rule is left out but still passes the walk on.
func (g *ruleGraph) dependents(seeds []string) map[string]string {
	seen := map[string]bool{}
	var stack []string
	push := func(l string) {
		if !seen[l] {
			seen[l] = true
			stack = append(stack, l)
		}
	}
	for _, s := range seeds {
		if pkg, ok := strings.CutSuffix(s, ":all"); ok {
			for _, r := range g.packages[pkg] {
				push(r)
			}
			continue
		}
		push(s)
	}
	out := map[string]string{}
	for len(stack) > 0 {
		l := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if kind, ok := g.kinds[l]; ok && !g.manual[l] {
			out[l] = kind
		}
		for _, c := range g.consumers[l] {
			push(c)
		}
		for _, o := range g.outputs[l] {
			push(o)
		}
	}
	return out
}
