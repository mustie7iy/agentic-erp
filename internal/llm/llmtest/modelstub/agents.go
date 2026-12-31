package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// AgentScript is the try-out's canned answer of one recommending agent
// (scripts/try-it/agents, docs/try-it.md): the request is the agent's when
// its system prompt matches System, and each of its turns is played in a
// session's order by the number of turns the session's messages already
// hold, so two sessions at once never share a turn. Every value an answer
// names (the session, the objects, the lines the agent's run computed) is
// read from the request's prompt, or from what the session's tools
// returned (Call.Read), never written in the script.
type AgentScript struct {
	// Agent names the agent, for the stand-in's errors.
	Agent string `json:"agent"`
	// System is a regular expression the request's system prompt matches.
	System string `json:"system"`
	// Vars are values read from the prompt: the first group of the
	// expression's first match.
	Vars map[string]string `json:"vars"`
	// Lists are values read from the prompt: the first group of each
	// match of the expression, one per line, in the prompt's order.
	Lists map[string]string `json:"lists"`
	// Turns are played in order; a turn whose calls all fall away is
	// skipped.
	Turns []AgentTurn `json:"turns"`
}

// AgentTurn is one model turn: its tool calls, or a final text.
type AgentTurn struct {
	Calls []Call `json:"calls,omitempty"`
	Final string `json:"final,omitempty"`
}

// Call is a tool call of a turn: made when the prompt matches every
// expression of When and none of Unless, and, with Each, once per match of
// Each, whose named groups are values beside the script's.
type Call struct {
	When   []string `json:"when,omitempty"`
	Unless []string `json:"unless,omitempty"`
	Each   string   `json:"each,omitempty"`
	// Read are values read from the tool results the session holds: the
	// first group of the expression's first match, a {{name}} in it the
	// value of that name, matched as it is written. A figure an answer
	// states is so one a tool returned.
	Read  map[string]string `json:"read,omitempty"`
	Tool  string            `json:"tool"`
	Input json.RawMessage   `json:"input"`
}

// MaxCallsPerTurn is the most tool calls one turn makes: a turn's calls
// beyond it go to the turns after it. The agent runs one turn's calls at
// once, each two requests to the API (the call and its record), and the
// API limits a principal's requests (ERP_RATE_LIMIT_PRINCIPAL, 50 a
// second, 100 at once): an access review of every principal in one turn
// had some recommendations refused with 429 in the try-out. With -pace
// the turns come no faster than a model's.
const MaxCallsPerTurn = 5

// message is what the stand-in reads of a Messages request: the system
// prompt, a text or text blocks, and the messages, the first of them the
// prompt.
type message struct {
	System   json.RawMessage `json:"system"`
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
}

// texts is a content's text: a string, or the text of its text blocks.
func texts(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &blocks) // neither a string nor blocks: no text, which no script's system matches
	var out []string
	for _, b := range blocks {
		if b.Type == "text" {
			out = append(out, b.Text)
		}
	}
	return strings.Join(out, "\n")
}

// results is the text of a content's tool results, one after another, each
// a string's or its text blocks'; nothing for a content without any.
func results(raw json.RawMessage) string {
	var blocks []struct {
		Type    string          `json:"type"`
		Content json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(raw, &blocks) // no blocks: no tool result
	var out []string
	for _, b := range blocks {
		if b.Type == "tool_result" {
			out = append(out, texts(b.Content))
		}
	}
	return strings.Join(out, "\n")
}

// load reads the agent scripts of dir, in the order of their names; a
// directory that does not exist holds none.
func load(dir string) ([]AgentScript, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("the agent scripts: %w", err)
	}
	var scripts []AgentScript
	for _, name := range names {
		raw, err := os.ReadFile(name) // #nosec G304 -- the try-out names its own directory
		if err != nil {
			return nil, fmt.Errorf("read the agent script %s: %w", filepath.Base(name), err)
		}
		var s AgentScript
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("the agent script %s is no script: %w", filepath.Base(name), err)
		}
		scripts = append(scripts, s)
	}
	return scripts, nil
}

// agentReply is the answer of the agent script whose system the request
// matches, at the session's turn; ok is false when no script matches or
// dir is empty.
func agentReply(dir string, body []byte) (content []map[string]any, stop string, ok bool, err error) {
	if dir == "" {
		return nil, "", false, nil
	}
	var m message
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, "", true, fmt.Errorf("the request's messages are not messages: %w", err)
	}
	scripts, err := load(dir)
	if err != nil {
		return nil, "", true, err
	}
	system := texts(m.System)
	for _, s := range scripts {
		re, err := regexp.Compile(s.System)
		if err != nil {
			return nil, "", true, fmt.Errorf("agent script %s: its system is no expression: %w", s.Agent, err)
		}
		if s.System != "" && re.MatchString(system) {
			content, stop, err := s.play(m)
			return content, stop, true, err
		}
	}
	return nil, "", false, nil
}

// play is the script's turn for the session: the number of the model's
// turns its messages hold, among the turns the prompt leaves. The turns
// after it are not built: what their calls read is not there yet.
func (s AgentScript) play(m message) ([]map[string]any, string, error) {
	prompt, read, played := "", "", 0
	for i, msg := range m.Messages {
		switch {
		case i == 0:
			prompt = texts(msg.Content)
		case msg.Role == "assistant":
			played++
		default:
			read += results(msg.Content) + "\n"
		}
	}
	values, err := s.values(prompt)
	if err != nil {
		return nil, "", err
	}
	var turns [][]map[string]any
	for i, t := range s.Turns {
		if len(turns) > played {
			break
		}
		if t.Final != "" {
			turns = append(turns, []map[string]any{{"type": "text", "text": t.Final}})
			continue
		}
		calls, err := t.calls(prompt, read, values)
		if err != nil {
			return nil, "", fmt.Errorf("agent script %s, turn %d: %w", s.Agent, i+1, err)
		}
		for len(calls) > 0 {
			n := min(len(calls), MaxCallsPerTurn)
			for j, c := range calls[:n] {
				c["id"] = fmt.Sprintf("toolu_standin_%d_%d", len(turns)+1, j+1)
			}
			turns = append(turns, calls[:n])
			calls = calls[n:]
		}
	}
	if played >= len(turns) {
		return nil, "", fmt.Errorf("agent script %s: its %d turns are played", s.Agent, len(turns))
	}
	if turns[played][0]["type"] == "text" {
		return turns[played], "end_turn", nil
	}
	return turns[played], "tool_use", nil
}

// values are the script's vars and lists read from the prompt.
func (s AgentScript) values(prompt string) (map[string]string, error) {
	values := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(s.Vars)) {
		re, err := regexp.Compile(s.Vars[name])
		if err != nil {
			return nil, fmt.Errorf("agent script %s: var %s is no expression: %w", s.Agent, name, err)
		}
		if found := re.FindStringSubmatch(prompt); len(found) > 1 {
			values[name] = found[1]
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.Lists)) {
		re, err := regexp.Compile(s.Lists[name])
		if err != nil {
			return nil, fmt.Errorf("agent script %s: list %s is no expression: %w", s.Agent, name, err)
		}
		var items []string
		for _, found := range re.FindAllStringSubmatch(prompt, -1) {
			if len(found) > 1 {
				items = append(items, found[1])
			}
		}
		if len(items) > 0 {
			values[name] = strings.Join(items, "\n")
		}
	}
	return values, nil
}

// calls are the turn's tool calls the prompt leaves, each input filled from
// the prompt and from read, what the session's tools returned.
func (t AgentTurn) calls(prompt, read string, values map[string]string) ([]map[string]any, error) {
	var out []map[string]any
	for _, c := range t.Calls {
		applies, err := c.applies(prompt)
		if err != nil {
			return nil, err
		}
		if !applies {
			continue
		}
		each, err := c.matches(prompt, values)
		if err != nil {
			return nil, err
		}
		for _, v := range each {
			if err := c.reads(read, v); err != nil {
				return nil, err
			}
			input, err := fillValues(string(c.Input), v)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{"type": "tool_use", "name": c.Tool, "input": json.RawMessage(input)})
		}
	}
	return out, nil
}

// applies says whether the prompt matches every When and no Unless.
func (c Call) applies(prompt string) (bool, error) {
	for _, cond := range []struct {
		exprs []string
		want  bool
	}{{c.When, true}, {c.Unless, false}} {
		for _, expr := range cond.exprs {
			re, err := regexp.Compile(expr)
			if err != nil {
				return false, fmt.Errorf("%q is no expression: %w", expr, err)
			}
			if re.MatchString(prompt) != cond.want {
				return false, nil
			}
		}
	}
	return true, nil
}

// reads adds the values of Read to v, in the order of their names; one
// the tool results do not give stays without a value, which an input
// naming it is refused for.
func (c Call) reads(results string, v map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(c.Read)) {
		expr := placeholder.ReplaceAllStringFunc(c.Read[name], func(m string) string {
			return regexp.QuoteMeta(v[placeholder.FindStringSubmatch(m)[1]])
		})
		re, err := regexp.Compile(expr)
		if err != nil {
			return fmt.Errorf("read %s is no expression: %w", name, err)
		}
		if found := re.FindStringSubmatch(results); len(found) > 1 {
			v[name] = found[1]
		}
	}
	return nil
}

// matches are the values of each call, its own to add to: the script's
// alone without Each, else beside them each match's named groups.
func (c Call) matches(prompt string, values map[string]string) ([]map[string]string, error) {
	if c.Each == "" {
		return []map[string]string{maps.Clone(values)}, nil
	}
	re, err := regexp.Compile(c.Each)
	if err != nil {
		return nil, fmt.Errorf("each %q is no expression: %w", c.Each, err)
	}
	var out []map[string]string
	for _, found := range re.FindAllStringSubmatch(prompt, -1) {
		v := map[string]string{}
		for k, x := range values {
			v[k] = x
		}
		for i, name := range re.SubexpNames() {
			if name != "" {
				v[name] = found[i]
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// errNoValue refuses an input naming a value nothing gave.
var errNoValue = errors.New("neither the prompt nor the tools' answers give a value for")

// fillValues replaces each {{name}} of input with its value, as JSON
// string content. The input is a script's JSON, in which a {{name}} can
// stand only inside a string, so the filled input is JSON too.
func fillValues(input string, values map[string]string) (string, error) {
	var missing error
	out := placeholder.ReplaceAllStringFunc(input, func(m string) string {
		name := placeholder.FindStringSubmatch(m)[1]
		v, ok := values[name]
		if !ok {
			missing = fmt.Errorf("%w {{%s}}", errNoValue, name)
			return m
		}
		quoted, _ := json.Marshal(v) // a string always encodes
		return string(quoted[1 : len(quoted)-1])
	})
	if missing != nil {
		return "", missing
	}
	return out, nil
}
