package selfupdate

import (
	"strconv"

	"go.yaml.in/yaml/v3"
)

// Choice returns self_update from the app section of a launcher
// configuration, or nil when the user has not been asked yet.
func Choice(config []byte) *bool {
	var file struct {
		App struct {
			SelfUpdate *bool `yaml:"self_update"`
		} `yaml:"app"`
	}
	yaml.Unmarshal(config, &file)
	return file.App.SelfUpdate
}

// SetChoice returns the configuration with self_update set in its app
// section. Everything else stays, comments included.
func SetChoice(config []byte, enabled bool) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(config, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{}}}
	}
	*child(child(doc.Content[0], "app"), "self_update") = yaml.Node{
		Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(enabled)}
	return yaml.Marshal(&doc)
}

// child returns the value of key in mapping and adds it when missing.
func child(mapping *yaml.Node, key string) *yaml.Node {
	if mapping.Kind != yaml.MappingNode {
		*mapping = yaml.Node{Kind: yaml.MappingNode}
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	value := &yaml.Node{}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	return value
}
