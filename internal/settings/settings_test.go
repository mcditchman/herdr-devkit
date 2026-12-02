package settings

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const command = `"C:/Users/me/go/bin/herdr-devkit.exe" hook`

// existing is a settings file shaped like a real one: other keys around
// "hooks", another tool's hooks on the same events, a matcher group, and
// characters JSON tools like to escape.
const existing = `{
  "permissions": {
    "allow": [
      "Bash(grep -E \"\\\\.\\(cs\\)$\")"
    ]
  },
  "model": "opus",
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "C:/Users/me/.orca/agent-hooks/claude-hook.cmd || echo {}",
            "timeout": 10
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "matcher": "AskUserQuestion",
        "hooks": [
          {
            "type": "command",
            "command": "powershell -File \"C:\\x.ps1\""
          }
        ]
      }
    ]
  },
  "statusLine": {
    "type": "command",
    "command": "echo — <ok> & done"
  },
  "theme": "dark"
}
`

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()

	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, data)
	}

	return v
}

func topKeys(t *testing.T, data []byte) []string {
	t.Helper()

	o, err := parseObject(data)
	if err != nil {
		t.Fatal(err)
	}

	keys := make([]string, len(o))
	for i, m := range o {
		keys[i] = m.Key
	}

	return keys
}

// ours lists, per event, the hook commands of ours found there.
func ours(t *testing.T, data []byte) map[string][]map[string]any {
	t.Helper()

	found := map[string][]map[string]any{}
	hooks, _ := decode(t, data)["hooks"].(map[string]any)

	for event, groups := range hooks {
		for _, g := range groups.([]any) {
			group := g.(map[string]any)
			for _, h := range group["hooks"].([]any) {
				cmd := h.(map[string]any)
				if strings.Contains(cmd["command"].(string), Marker) {
					entry := map[string]any{"matcher": group["matcher"], "async": cmd["async"], "timeout": cmd["timeout"]}
					found[event] = append(found[event], entry)
				}
			}
		}
	}

	return found
}

func TestInstallAddsEveryHook(t *testing.T) {
	out, err := Install([]byte(existing), command)
	if err != nil {
		t.Fatal(err)
	}

	found := ours(t, out)
	if len(found) != len(Hooks) {
		t.Errorf("events with our hook = %d, want %d", len(found), len(Hooks))
	}

	for _, h := range Hooks {
		entries := found[h.Event]
		if len(entries) != 1 {
			t.Errorf("%s: %d of our hooks, want 1", h.Event, len(entries))
			continue
		}

		e := entries[0]
		if h.Matcher != "" && e["matcher"] != h.Matcher {
			t.Errorf("%s matcher = %v, want %q", h.Event, e["matcher"], h.Matcher)
		}

		if h.Matcher == "" && e["matcher"] != nil {
			t.Errorf("%s should have no matcher, has %v", h.Event, e["matcher"])
		}

		if (e["async"] == true) != h.Async {
			t.Errorf("%s async = %v, want %v", h.Event, e["async"], h.Async)
		}
	}
}

func TestInstallKeepsEverythingElse(t *testing.T) {
	out, err := Install([]byte(existing), command)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := topKeys(t, out), []string{"permissions", "model", "hooks", "statusLine", "theme"}; !reflect.DeepEqual(got, want) {
		t.Errorf("top-level keys = %v, want %v in that order", got, want)
	}

	before, after := decode(t, []byte(existing)), decode(t, out)
	for _, k := range []string{"permissions", "model", "statusLine", "theme"} {
		if !reflect.DeepEqual(before[k], after[k]) {
			t.Errorf("%s changed: %v -> %v", k, before[k], after[k])
		}
	}

	// Other tools' hooks come first and are unchanged.
	start := after["hooks"].(map[string]any)["SessionStart"].([]any)
	if !reflect.DeepEqual(start[0], before["hooks"].(map[string]any)["SessionStart"].([]any)[0]) {
		t.Errorf("the existing SessionStart hook changed: %v", start[0])
	}

	if !reflect.DeepEqual(after["hooks"].(map[string]any)["PreToolUse"], before["hooks"].(map[string]any)["PreToolUse"]) {
		t.Error("an event this tool does not use changed")
	}

	if !strings.HasSuffix(string(out), "}\n") || !strings.Contains(string(out), "\n  \"model\": \"opus\",\n") {
		t.Errorf("output should be two-space indented with a trailing newline:\n%s", out)
	}
}

func TestInstallTwiceIsTheSame(t *testing.T) {
	once, err := Install([]byte(existing), command)
	if err != nil {
		t.Fatal(err)
	}

	twice, err := Install(once, command)
	if err != nil {
		t.Fatal(err)
	}

	if string(once) != string(twice) {
		t.Errorf("a second install changed the file:\n%s\n---\n%s", once, twice)
	}
}

func TestInstallReplacesAnOldCommand(t *testing.T) {
	old, _ := Install([]byte(existing), `"C:/old/herdr-devkit.exe" hook`)

	out, err := Install(old, command)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(out), "C:/old/") {
		t.Error("the old command should be gone")
	}

	for event, entries := range ours(t, out) {
		if len(entries) != 1 {
			t.Errorf("%s has %d of our hooks, want 1", event, len(entries))
		}
	}
}

func TestUninstallRestoresTheOriginal(t *testing.T) {
	installed, err := Install([]byte(existing), command)
	if err != nil {
		t.Fatal(err)
	}

	out, err := Uninstall(installed)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(decode(t, out), decode(t, []byte(existing))) {
		t.Errorf("uninstall did not restore the original:\n%s", out)
	}

	if got, want := topKeys(t, out), topKeys(t, []byte(existing)); !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %v, want %v", got, want)
	}
}

func TestUninstallKeepsOtherHooksInASharedGroup(t *testing.T) {
	shared := `{"hooks":{"Stop":[{"hooks":[
		{"type":"command","command":"other-tool"},
		{"type":"command","command":"\"/x/herdr-devkit\" hook","async":true}
	]}]}}`

	out, err := Uninstall([]byte(shared))
	if err != nil {
		t.Fatal(err)
	}

	stop := decode(t, out)["hooks"].(map[string]any)["Stop"].([]any)
	commands := stop[0].(map[string]any)["hooks"].([]any)
	if len(commands) != 1 || commands[0].(map[string]any)["command"] != "other-tool" {
		t.Errorf("Stop hooks = %v, want only other-tool", commands)
	}
}

func TestUninstallDropsEmptiedHooks(t *testing.T) {
	installed, _ := Install([]byte(`{"theme":"dark"}`), command)

	out, err := Uninstall(installed)
	if err != nil {
		t.Fatal(err)
	}

	if got := string(out); got != "{\n  \"theme\": \"dark\"\n}\n" {
		t.Errorf("Uninstall = %q, want only the theme", got)
	}
}

func TestInstallIntoEmptySettings(t *testing.T) {
	for _, content := range []string{"", "  \n", "{}", `{"hooks":null}`} {
		out, err := Install([]byte(content), command)
		if err != nil {
			t.Fatalf("Install(%q): %v", content, err)
		}

		if len(ours(t, out)) != len(Hooks) {
			t.Errorf("Install(%q) did not add every hook", content)
		}
	}
}

func TestMalformedEventIsLeftAlone(t *testing.T) {
	out, err := Install([]byte(`{"hooks":{"Weird":"not a list"}}`), command)
	if err != nil {
		t.Fatal(err)
	}

	if decode(t, out)["hooks"].(map[string]any)["Weird"] != "not a list" {
		t.Error("an event that is not a list should be kept as written")
	}
}

func TestBadSettingsAreRefused(t *testing.T) {
	for _, content := range []string{"[1,2]", "{not json", `{"a":1} trailing`, `{"hooks":[1]}`} {
		if _, err := Install([]byte(content), command); err == nil {
			t.Errorf("Install(%q) should fail", content)
		}
	}

	if _, err := Install([]byte(`{"hooks":{"Stop":{"not":"a list"}}}`), command); err == nil {
		t.Error("an event of ours that is not a list should fail, not be overwritten")
	}
}

func TestInstallRefusesACommandItCannotFindAgain(t *testing.T) {
	if _, err := Install([]byte("{}"), `"/bin/other" hook`); err == nil {
		t.Error("a command without the marker could never be uninstalled")
	}
}

func TestCommand(t *testing.T) {
	if got := Command(`C:\Users\me\go\bin\herdr-devkit.exe`); got != `"C:/Users/me/go/bin/herdr-devkit.exe" hook` {
		t.Errorf("Command = %s", got)
	}
}

func TestNeighbourCommandsKeepTheirCharacters(t *testing.T) {
	in := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"a && b < c > d"}]}]}}`

	out, err := Install([]byte(in), command)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(out), `"a && b < c > d"`) {
		t.Errorf("a neighbour's command was re-escaped:\n%s", out)
	}

	back, err := Uninstall(out)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(back), `"a && b < c > d"`) {
		t.Errorf("uninstall re-escaped a neighbour's command:\n%s", back)
	}
}

func TestInstallReplacesHooksFromTheOldName(t *testing.T) {
	old := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"\"C:/go/bin/herdr-app-vitals.exe\" hook","async":true}]}],
		"SessionEnd":[{"hooks":[{"type":"command","command":"\"C:/go/bin/herdr-app-vitals.exe\" hook"}]}]}}`

	out, err := Install([]byte(old), command)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(out), "herdr-app-vitals") {
		t.Errorf("hooks under the old name should be replaced: %s", out)
	}

	for event, entries := range ours(t, out) {
		if len(entries) != 1 {
			t.Errorf("%s has %d of our hooks, want 1", event, len(entries))
		}
	}

	back, err := Uninstall([]byte(old))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(back), "herdr-app-vitals") {
		t.Errorf("uninstall should remove hooks under the old name: %s", back)
	}
}
