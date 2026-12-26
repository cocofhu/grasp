package config

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// DecodePlugin applies only this plugin's portion of the startup snapshot.
// Decode it with KnownFields too, since decoding a yaml.Node directly would
// silently ignore misspelled options in plugin-owned config structs.
func (c *Config) DecodePlugin(name string, target any) error {
	node, ok := c.Plugins[name]
	if !ok {
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("plugins.%s must be a mapping", name)
	}
	data, err := yaml.Marshal(&node)
	if err == nil {
		err = decode(data, target)
	}
	if err != nil {
		return fmt.Errorf("plugins.%s: %w", name, err)
	}
	return nil
}

func (c *Config) current() *Config {
	if live := GetConfig(); live != nil {
		return live
	}
	return c
}

// DecodeCurrentPlugin lets a feature recheck its own policy after a reload.
func (c *Config) DecodeCurrentPlugin(name string, target any) error {
	return c.current().DecodePlugin(name, target)
}
