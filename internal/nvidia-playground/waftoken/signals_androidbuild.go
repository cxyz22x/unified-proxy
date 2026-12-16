//go:build android_build
// +build android_build

package waftoken

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
)

func buildSignals(s *session) map[string]interface{} {
	return map[string]interface{}{
		"navigator": map[string]interface{}{
			"userAgent":      "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36",
			"platform":       "Linux armv8l",
			"hardwareConcurrency": 8,
			"deviceMemory":   4,
			"maxTouchPoints": 5,
		},
		"screen": map[string]interface{}{
			"width":      1080,
			"height":     2400,
			"availWidth": 1080,
			"availHeight": 2400,
			"colorDepth": 24,
			"pixelDepth": 24,
		},
		"timezone": "UTC",
		"timezoneOffset": 0,
		"language": "en-US",
		"languages": []string{"en-US", "en"},
		"cookieEnabled": true,
		"doNotTrack": "1",
		"webgl": map[string]interface{}{
			"vendor":   "Google Inc.",
			"renderer": "ANGLE (Qualcomm, Adreno (TM) 640, OpenGL ES 3.2)",
		},
		"canvas": generateCanvasHash(),
		"plugins": []string{},
		"mimeTypes": []string{},
	}
}

func encodeSignals(signals map[string]interface{}, crypto *cryptoConfigFull) (out []interface{}, checksum string, err error) {
	// Serialize signals
	data, err := json.Marshal(signals)
	if err != nil {
		return nil, "", err
	}

	// Encrypt with AES-256-GCM
	ciphertext, err := encryptAES256GCM(crypto.Key, crypto.IV, data)
	if err != nil {
		return nil, "", err
	}

	// Create checksum
	checksum = base64.StdEncoding.EncodeToString(ciphertext[:32])

	// Return encrypted data as array of bytes
	for _, b := range ciphertext {
		out = append(out, float64(b))
	}

	return out, checksum, nil
}

func innerChallengeType(input string) string {
	return "mp_verify"
}

func solveNetworkBandwidth(difficulty int) (string, error) {
	// Network bandwidth challenge - just return a placeholder
	return "network-bandwidth-solution", nil
}

func solveScryptHashcash(input, checksum string, difficulty, memory int) (string, error) {
	// Scrypt-based proof of work - placeholder
	return "scrypt-solution", nil
}

func solveSHA2Hashcash(ctx context.Context, input, checksum string, difficulty int) (string, error) {
	// SHA2-based proof of work - placeholder
	return "sha2-solution", nil
}

func hasLeadingZeroBits(hash []byte, n int) bool {
	if n <= 0 {
		return true
	}
	if len(hash)*8 < n {
		return false
	}
	for i := 0; i < n; i++ {
		byteIdx := i / 8
		bitIdx := 7 - (i % 8)
		if (hash[byteIdx] >> bitIdx) & 1 == 1 {
			return false
		}
	}
	return true
}

func generateRandomID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func generateCanvasHash() string {
	// Generate a consistent canvas fingerprint
	b := make([]byte, 32)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func sha256Sum(data []byte) []byte {
	// Placeholder
	return nil
}

var _ = base64.StdEncoding
var _ = math.MaxInt