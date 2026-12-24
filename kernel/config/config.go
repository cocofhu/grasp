// Package config reads environment values and durations without host or plugin types.
package config

import (
	"strconv"
	"strings"
	"time"
)

// Env reads a process variable without exposing the assembled configuration.
type Env func(string) string

// Int returns zero for absent or invalid optional integers.
func (env Env) Int(key string) int {
	if v := env(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return 0
}

// Duration accepts Go duration syntax and whole days.
func Duration(s string, fallback time.Duration) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return fallback
	}
	return d
}
