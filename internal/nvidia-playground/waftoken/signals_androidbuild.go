//go:build android_build
// +build android_build

package waftoken

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	mrand "math/rand"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"
)

// generateRandomID generates a random 16-byte hex ID
func generateRandomID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// generateCanvasHash generates a random 32-byte hex canvas hash
func generateCanvasHash() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// sha256Sum returns SHA256 hash of data
func sha256Sum(data []byte) []byte {
	h := sha256.Sum256(data)
	return h[:]
}

func buildSignals(s *session) map[string]interface{} {
	now := time.Now()
	startTime := now.Add(-time.Duration(mrand.Intn(200)+100) * time.Millisecond)
	hwConc := []int{4, 8, 12, 16}[mrand.Intn(4)]
	devMem := []int{4, 8, 8, 16}[mrand.Intn(4)]
	dpr := []float64{1.0, 1.25, 1.5}[mrand.Intn(3)]

	gpus := []struct{ vendor, renderer string }{
		{"Google Inc. (Qualcomm)", "ANGLE (Qualcomm, Adreno (TM) 640, OpenGL ES 3.2)"},
		{"Google Inc. (Qualcomm)", "ANGLE (Qualcomm, Adreno (TM) 650, OpenGL ES 3.2)"},
		{"Google Inc. (ARM)", "ANGLE (ARM, Mali-G76, OpenGL ES 3.2)"},
	}
	gpu := gpus[mrand.Intn(len(gpus))]

	sigVer := s.crypto.signalVer
	if sigVer == "" {
		sigVer = "2.4.0"
	}

	return map[string]interface{}{
		"version": sigVer,
		"navigator": map[string]interface{}{
			"userAgent": s.userAgent, "appCodeName": "Mozilla", "appName": "Netscape",
			"appVersion": strings.TrimPrefix(s.userAgent, "Mozilla/"),
			"language":   "en-US", "languages": []string{"en-US", "en"},
			"platform": "Linux armv8l", "product": "Gecko", "productSub": "20030107",
			"vendor": "Google Inc.", "vendorSub": "",
			"hardwareConcurrency": hwConc, "maxTouchPoints": 5,
			"cookieEnabled": true, "onLine": true, "deviceMemory": devMem,
			"pdfViewerEnabled": true, "webdriver": false,
		},
		"screen": map[string]interface{}{
			"width": s.screenW, "height": s.screenH,
			"availWidth": s.screenW, "availHeight": s.screenH - 40,
			"colorDepth": 24, "pixelDepth": 24,
		},
		"window": map[string]interface{}{
			"innerWidth": s.screenW, "innerHeight": s.screenH - 117,
			"outerWidth": s.screenW, "outerHeight": s.screenH,
			"devicePixelRatio": dpr,
		},
		"tz":     map[string]interface{}{"offset": -300, "timezone": "America/New_York"},
		"time":   map[string]interface{}{"start": startTime.UnixMilli(), "elapsed": mrand.Intn(200) + 100},
		"canvas": map[string]interface{}{"hash": generateCanvasHash()},
		"gpu": map[string]interface{}{
			"vendor": gpu.vendor, "renderer": gpu.renderer,
			"extensions":    mrand.Intn(10) + 30,
			"viewportWidth": s.screenW, "viewportHeight": s.screenH - 117,
		},
		"math": map[string]interface{}{
			"acos": 1.4473588658278522, "acosh": 709.889355822726,
			"asin": 0.12343746096704435, "asinh": 0.881373587019543,
			"atan": 0.4636476090008061, "atanh": 0.5493061443340549,
			"cos": -0.4161468365471424, "cosh": 1.5430806348152437,
			"exp": 2.718281828459045, "expm1": 1.718281828459045,
			"log": 0.6931471805599453, "sin": 0.8414709848078965,
			"sinh": 1.1752011936438014, "sqrt": 1.4142135623730951,
			"tan": -1.5574077246549023, "tanh": 0.7615941559557649,
		},
		"fonts": map[string]interface{}{
			"count": []int{42, 48, 55, 63}[mrand.Intn(4)],
			"hash":  fmt.Sprintf("%x", sha256Sum([]byte(fmt.Sprintf("fonts_%d_%d", s.screenW, mrand.Int())))),
		},
		"plugins": map[string]interface{}{
			"count": 5,
			"hash":  fmt.Sprintf("%x", sha256Sum([]byte("PDF Viewer,Chrome PDF Viewer,Chromium PDF Viewer,Microsoft Edge PDF Viewer,WebKit built-in PDF"))),
		},
		"perf": map[string]interface{}{
			"navigationStart": startTime.Add(-time.Duration(mrand.Intn(2000)+500) * time.Millisecond).UnixMilli(),
		},
		"stealth": map[string]interface{}{
			"webdriver": false, "phantom": false, "nightmare": false, "selenium": false,
			"domAutomation": false, "chromiumBrowser": true,
			"languageInconsist": false, "platformInconsist": false, "permissions": true,
		},
		"batt": map[string]interface{}{
			"charging": true, "chargingTime": 0, "dischargingTime": nil,
			"level": []float64{0.85, 0.90, 0.95, 1.0}[mrand.Intn(4)],
		},
		"amazonUseragent": s.userAgent,
		"client":          "Browser",
		"tVersion":        sigVer,
		"id":              generateRandomID(),
		"errors":          []interface{}{},
	}
}

func encodeSignals(signals map[string]interface{}, crypto *cryptoConfigFull) (out []interface{}, checksum string, err error) {
	jsonData, err := json.Marshal(signals)
	if err != nil {
		return nil, "", err
	}
	checksum = fmt.Sprintf("%x", crc32.ChecksumIEEE(jsonData))

	block, err := aes.NewCipher(crypto.key)
	if err != nil {
		return nil, "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, "", err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", err
	}
	sealed := gcm.Seal(nil, nonce, []byte(checksum+"#"+string(jsonData)), nil)
	tagSize := gcm.Overhead()
	ciphertext := sealed[:len(sealed)-tagSize]
	tag := sealed[len(sealed)-tagSize:]

	encrypted := base64.StdEncoding.EncodeToString(nonce) + "::" +
		hex.EncodeToString(tag) + "::" + hex.EncodeToString(ciphertext)

	arr := []interface{}{
		map[string]interface{}{
			"name":  crypto.identifier,
			"value": map[string]interface{}{"Present": encrypted},
		},
	}
	return arr, checksum, nil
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