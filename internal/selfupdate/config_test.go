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
		"":                                    "app:\n    self_update: true\n",
		"# Mine":                              "# Mine\napp:\n    self_update: true\n",
		"# Mine\n# only\n":                    "# Mine\n# only\napp:\n    self_update: true\n",
		"app:\n":                              "app:\n    self_update: true\n",
		"app:\n  self_update: false # mine\n": "app:\n    self_update: true # mine\n",
		"# Mine\ncommon:\n  args: [-private-window] # always\napp:\n  profile: work\n  multiple_instances: true\n": "# Mine\ncommon:\n    args: [-private-window] # always\napp:\n    profile: work\n    multiple_instances: true\n    self_update: true\n",
		// The settings behind an anchor stay in use.
		"base: &base\n  profile: work\napp: *base\n": "base: &base\n    profile: work\n    self_update: true\napp: *base\n",
	} {
		got, err := SetChoice([]byte(config), true)
		if err != nil || string(got) != want {
			t.Errorf("SetChoice(%q) = %q, %v, want %q", config, got, err, want)
		}
		if choice := Choice(got); choice == nil || !*choice {
			t.Errorf("choice not readable from %q", got)
		}
	}
	if got, _ := SetChoice([]byte("app:\n    self_update: true\n"), false); string(got) != "app:\n    self_update: false\n" {
		t.Errorf("choice not switched off: %q", got)
	}
	for _, config := range []string{
		"app: [broken\n",
		"app: text\n",
		"- list\n",
		"app:\n  profile: work\n---\nother: 1\n",
	} {
		if got, err := SetChoice([]byte(config), true); err == nil {
			t.Errorf("SetChoice(%q) = %q, want an error", config, got)
		}
	}
}
