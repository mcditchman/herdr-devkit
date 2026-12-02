// Package settings adds this tool's hooks to Claude Code's settings.json and
// takes them out again, leaving everything else as it was: other keys keep
// their order and values, and other hooks are not touched.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Marker identifies this tool's hook commands; Install replaces and Uninstall
// removes every hook whose command contains it.
const Marker = "herdr-devkit"

// legacyMarkers are names this tool's hooks had before; their hooks are
// replaced and removed too.
var legacyMarkers = []string{"herdr-app-vitals"}

// isOurs reports whether a hook command is this tool's, under any name.
func isOurs(command string) bool {
	for _, m := range append([]string{Marker}, legacyMarkers...) {
		if strings.Contains(command, m) {
			return true
		}
	}

	return false
}

// Hook is one hook registration this tool needs.
type Hook struct {
	Event   string
	Matcher string
	// Async hooks run in the background, so Claude never waits on them.
	Async   bool
	Timeout int
}

// Hooks are the registrations Install adds. SessionEnd runs in the
// foreground: Claude Code is exiting, and a background hook may not finish.
var Hooks = []Hook{
	{Event: "SessionStart", Async: true, Timeout: 10},
	{Event: "SessionEnd", Timeout: 2},
	{Event: "UserPromptSubmit", Async: true, Timeout: 10},
	{Event: "PostToolUse", Matcher: "^(Monitor|TaskStop|Agent|Task)$", Async: true, Timeout: 10},
	{Event: "PostToolBatch", Async: true, Timeout: 10},
	{Event: "PostCompact", Async: true, Timeout: 10},
	{Event: "SubagentStart", Async: true, Timeout: 10},
	{Event: "SubagentStop", Async: true, Timeout: 10},
	{Event: "Stop", Async: true, Timeout: 10},
}

// Command is the hook command for the binary at exe. Forward slashes work in
// every shell Claude Code runs hooks with, Windows included.
func Command(exe string) string {
	return `"` + strings.ReplaceAll(exe, `\`, "/") + `" hook`
}

// Install returns content with this tool's hooks registered to run command,
// replacing any it registered before.
func Install(content []byte, command string) ([]byte, error) {
	if !strings.Contains(command, Marker) {
		return nil, fmt.Errorf("command %q does not name %s, so it could not be found to uninstall", command, Marker)
	}

	root, hooks, err := open(content)
	if err != nil {
		return nil, err
	}

	if hooks, err = without(hooks); err != nil {
		return nil, err
	}

	for _, h := range Hooks {
		group, err := marshal(newGroup(h, command))
		if err != nil {
			return nil, err
		}

		groups, _ := hooks.get(h.Event)

		var list []json.RawMessage
		if groups != nil {
			if err := json.Unmarshal(groups, &list); err != nil {
				return nil, fmt.Errorf("hooks.%s is not a list: %w", h.Event, err)
			}
		}

		list = append(list, group)

		raw, err := marshal(list)
		if err != nil {
			return nil, err
		}

		hooks.set(h.Event, raw)
	}

	return finish(root, hooks)
}

// Uninstall returns content without this tool's hooks.
func Uninstall(content []byte) ([]byte, error) {
	root, hooks, err := open(content)
	if err != nil {
		return nil, err
	}

	if hooks, err = without(hooks); err != nil {
		return nil, err
	}

	return finish(root, hooks)
}

type group struct {
	Matcher string        `json:"matcher,omitempty"`
	Hooks   []hookCommand `json:"hooks"`
}

type hookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Async   bool   `json:"async,omitempty"`
	Timeout int    `json:"timeout,omitempty"`
}

func newGroup(h Hook, command string) group {
	return group{
		Matcher: h.Matcher,
		Hooks:   []hookCommand{{Type: "command", Command: command, Async: h.Async, Timeout: h.Timeout}},
	}
}

// open parses the settings and their hooks object. Empty content is an empty
// settings file.
func open(content []byte) (object, object, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		content = []byte("{}")
	}

	root, err := parseObject(content)
	if err != nil {
		return nil, nil, fmt.Errorf("settings: %w", err)
	}

	hooks := object{}
	if raw, ok := root.get("hooks"); ok && string(raw) != "null" {
		if hooks, err = parseObject(raw); err != nil {
			return nil, nil, fmt.Errorf("settings hooks: %w", err)
		}
	}

	return root, hooks, nil
}

// finish puts hooks back into root and formats the result the way Claude Code
// writes the file: two-space indent and a trailing newline.
func finish(root, hooks object) ([]byte, error) {
	if len(hooks) == 0 {
		root.delete("hooks")
	} else {
		raw, err := hooks.marshal()
		if err != nil {
			return nil, err
		}

		root.set("hooks", raw)
	}

	raw, err := root.marshal()
	if err != nil {
		return nil, err
	}

	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}

	out.WriteByte('\n')

	return out.Bytes(), nil
}

// without removes this tool's hooks from every event, then any group and
// event they leave empty. Groups and events without them are kept as written.
func without(hooks object) (object, error) {
	kept := object{}

	for _, event := range hooks {
		var groups []json.RawMessage
		if err := json.Unmarshal(event.Value, &groups); err != nil {
			// Not ours to judge: leave a malformed event as it is.
			kept = append(kept, event)
			continue
		}

		changed := false
		var keptGroups []json.RawMessage

		for _, raw := range groups {
			g, err := parseObject(raw)
			if err != nil {
				keptGroups = append(keptGroups, raw)
				continue
			}

			commands, _ := g.get("hooks")

			var list []json.RawMessage
			if json.Unmarshal(commands, &list) != nil {
				keptGroups = append(keptGroups, raw)
				continue
			}

			var others []json.RawMessage
			for _, c := range list {
				var cmd struct {
					Command string `json:"command"`
				}
				if json.Unmarshal(c, &cmd) == nil && isOurs(cmd.Command) {
					continue
				}

				others = append(others, c)
			}

			switch {
			case len(others) == len(list):
				keptGroups = append(keptGroups, raw)
			case len(others) == 0:
				changed = true
			default:
				changed = true

				rawOthers, err := marshal(others)
				if err != nil {
					return nil, err
				}

				g.set("hooks", rawOthers)

				rebuilt, err := g.marshal()
				if err != nil {
					return nil, err
				}

				keptGroups = append(keptGroups, rebuilt)
			}
		}

		if !changed {
			kept = append(kept, event)
			continue
		}

		if len(keptGroups) == 0 {
			continue
		}

		raw, err := marshal(keptGroups)
		if err != nil {
			return nil, err
		}

		kept = append(kept, member{Key: event.Key, Value: raw})
	}

	return kept, nil
}

// object is a JSON object that keeps its keys in order.
type object []member

type member struct {
	Key   string
	Value json.RawMessage
}

func parseObject(data []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}

	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("not a JSON object")
	}

	var o object

	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}

		key, _ := tok.(string)

		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}

		o = append(o, member{Key: key, Value: value})
	}

	if _, err := dec.Token(); err != nil {
		return nil, err
	}

	if dec.More() {
		return nil, errors.New("trailing data after the object")
	}

	return o, nil
}

func (o object) get(key string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.Key == key {
			return m.Value, true
		}
	}

	return nil, false
}

func (o *object) set(key string, value json.RawMessage) {
	for i := range *o {
		if (*o)[i].Key == key {
			(*o)[i].Value = value
			return
		}
	}

	*o = append(*o, member{Key: key, Value: value})
}

func (o *object) delete(key string) {
	kept := (*o)[:0]
	for _, m := range *o {
		if m.Key != key {
			kept = append(kept, m)
		}
	}

	*o = kept
}

func (o object) marshal() (json.RawMessage, error) {
	var b bytes.Buffer
	b.WriteByte('{')

	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}

		key, err := marshal(m.Key)
		if err != nil {
			return nil, err
		}

		b.Write(key)
		b.WriteByte(':')

		if err := json.Compact(&b, m.Value); err != nil {
			return nil, err
		}
	}

	b.WriteByte('}')

	return b.Bytes(), nil
}

// marshal is json.Marshal without HTML escaping, so other tools' commands
// ("a && b", "<file>") are written back exactly as they were.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer

	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(v); err != nil {
		return nil, err
	}

	return bytes.TrimRight(b.Bytes(), "\n"), nil
}
