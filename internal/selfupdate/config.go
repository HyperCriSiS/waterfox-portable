package selfupdate

import (
	"bytes"
	"errors"
	"io"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// Choice returns self_update from the app section of a launcher
// configuration, or nil when the user has not decided yet.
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
// section. Everything else stays, comments included. A layout that cannot be
// changed without losing settings is refused.
func SetChoice(config []byte, enabled bool) ([]byte, error) {
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(config))
	if err := decoder.Decode(&doc); err == io.EOF {
		// Empty or nothing but comments, which a parsed document would drop.
		if len(config) > 0 && !bytes.HasSuffix(config, []byte("\n")) {
			config = append(config, '\n')
		}
		return append(config, "app:\n    self_update: "+strconv.FormatBool(enabled)+"\n"...), nil
	} else if err != nil {
		return nil, err
	}
	if decoder.Decode(&yaml.Node{}) != io.EOF {
		return nil, errors.New("configuration holds more than one document")
	}
	app, err := child(doc.Content[0], "app")
	if err != nil {
		return nil, err
	}
	value, err := child(app, "self_update")
	if err != nil {
		return nil, err
	}
	value.Kind, value.Tag, value.Value = yaml.ScalarNode, "!!bool", strconv.FormatBool(enabled)
	value.Style, value.Content, value.Alias = 0, nil, nil
	return yaml.Marshal(&doc)
}

// child returns the value of key in mapping and adds it when missing. Only an
// empty value becomes a mapping, anything else is the user's and stays.
func child(mapping *yaml.Node, key string) (*yaml.Node, error) {
	if mapping.Kind == yaml.AliasNode {
		mapping = mapping.Alias
	}
	if mapping.Kind == 0 || mapping.Tag == "!!null" {
		mapping.Kind, mapping.Tag, mapping.Value = yaml.MappingNode, "", ""
	}
	if mapping.Kind != yaml.MappingNode {
		return nil, errors.New("configuration has an unexpected layout")
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1], nil
		}
	}
	value := &yaml.Node{}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	return value, nil
}
