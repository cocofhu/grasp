package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// OptionType reports the value syntax of a configuration option.
//
//grasp:enum
type OptionType string

const (
	optionURL          OptionType = "URL"
	optionIPCIDRList   OptionType = "IP/CIDR list"
	optionOriginList   OptionType = "origin list"
	optionKeyValueList OptionType = "key-value list"
	optionHostPort     OptionType = "host:port"
	optionInteger      OptionType = "integer"
	optionInt          OptionType = "int"
	optionString       OptionType = "string"
	optionEnum         OptionType = "enum"
	optionPath         OptionType = "path"
	optionBoolean      OptionType = "boolean"
	optionDuration     OptionType = "duration"
)

var optionTypes = []OptionType{optionURL, optionIPCIDRList, optionOriginList, optionKeyValueList, optionHostPort, optionInteger, optionInt, optionString, optionEnum, optionPath, optionBoolean, optionDuration}

type descriptor struct {
	Env       string     `json:"env"`
	YAML      string     `json:"yaml"`
	Type      OptionType `json:"type"`
	Default   string     `json:"default"`
	Sensitive bool       `json:"sensitive"`
	ZH        string     `json:"zh"`
	EN        string     `json:"en"`
}

var configKey = regexp.MustCompile(`^GRASP_[A-Z0-9_]+$`)

// options discovers documentation beside the code that reads each setting.
// The command does not load a configuration or start any plugins.
func options(root string) ([]descriptor, error) {
	plugins, err := filepath.Glob(filepath.Join(root, "plugins", "*", "settings", "options.json"))
	if err != nil {
		return nil, err
	}
	paths := append([]string{filepath.Join(root, "cmd", "grasp", "config", "options.json")}, plugins...)
	seen := map[string]string{}
	var all []descriptor
	for _, path := range paths {
		values, err := readOptions(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, v := range values {
			if !configKey.MatchString(v.Env) || v.YAML == "" || !slices.Contains(optionTypes, v.Type) || v.EN == "" || v.ZH == "" {
				return nil, fmt.Errorf("%s: invalid descriptor for %q", path, v.Env)
			}
			if prev := seen[v.Env]; prev != "" {
				return nil, fmt.Errorf("%s: duplicate %s from %s", path, v.Env, prev)
			}
			seen[v.Env] = path
			all = append(all, v)
		}
	}
	return all, nil
}

func readOptions(path string) ([]descriptor, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var values []descriptor
	if err := decoder.Decode(&values); err != nil {
		return nil, err
	}
	if len(values) == 0 || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("expected a single nonempty array of options")
	}
	return values, nil
}
