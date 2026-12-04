package selfupdate

import "testing"

func TestChoice(t *testing.T) {
	for config, want := range map[string]string{
		"":                               "unset",
		"common:\n  args: []\n":          "unset",
		"app:\n":                         "unset",
		"app:\n  profile: default\n":     "unset",
		"app:\n  self_update: true\n":    "true",
		"app:\n  self_update: false\n":   "false",
		"self_update: true\napp: {}\n":   "unset",
		"app:\n  self_update: [broken\n": "unset",
	} {
		got := "unset"
		if choice := Choice([]byte(config)); choice != nil {
			got = map[bool]string{true: "true", false: "false"}[*choice]
		}
		if got != want {
			t.Errorf("Choice(%q) = %s, want %s", config, got, want)
		}
	}
}

func TestSetChoice(t *testing.T) {
	for config, want := range map[string]string{
		"":                             "app:\n    self_update: true\n",
		"app:\n":                       "app:\n    self_update: true\n",
		"app:\n  self_update: false\n": "app:\n    self_update: true\n",
		"# Mine\ncommon:\n  args: [-private-window] # always\napp:\n  profile: work\n  multiple_instances: true\n": "# Mine\ncommon:\n    args: [-private-window] # always\napp:\n    profile: work\n    multiple_instances: true\n    self_update: true\n",
	} {
		got, err := SetChoice([]byte(config), true)
		if err != nil || string(got) != want {
			t.Errorf("SetChoice(%q) = %q, %v, want %q", config, got, err, want)
		}
	}
	if got, _ := SetChoice([]byte("app:\n    self_update: true\n"), false); string(got) != "app:\n    self_update: false\n" {
		t.Errorf("choice not switched off: %q", got)
	}
	if _, err := SetChoice([]byte("app: [broken\n"), true); err == nil {
		t.Error("broken configuration accepted")
	}
}
