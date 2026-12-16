//go:build android_build
// +build android_build

package waftoken

import (
	"encoding/base64"
)

// cryptoConfig is the parsed output of extractConfig(script) for Android
type cryptoConfig struct {
	Key           string            `json:"key"`
	Identifier    string            `json:"identifier"`
	TypeNames     map[string]string `json:"typeNames"`
	SignalVersion string            `json:"signalVersion"`
}

// cryptoConfigFull holds the parsed crypto config for encryption (matches desktop)
type cryptoConfigFull struct {
	key        []byte
	identifier string
	typeNames  map[string]string
	signalVer  string
}

func (c *cryptoConfig) toFull() *cryptoConfigFull {
	key, _ := base64.StdEncoding.DecodeString(c.Key)
	return &cryptoConfigFull{
		key:        key,
		identifier: c.Identifier,
		typeNames:  c.TypeNames,
		signalVer:  c.SignalVersion,
	}
}