//go:build android_build
// +build android_build

package waftoken

// cryptoConfig is the parsed output of extractConfig(script) for Android
type cryptoConfig struct {
	Key           string            `json:"key"`
	IV            string            `json:"iv"`
	Identifier    string            `json:"identifier"`
	TypeNames     map[string]string `json:"typeNames"`
	SignalVersion string            `json:"signalVersion"`
	ChallengeType string            `json:"challengeType"`
}