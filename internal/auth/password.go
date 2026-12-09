package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

type passwordParameters struct {
	memory     uint32
	iterations uint32
	parallel   uint8
}

var (
	hashSlots   = make(chan struct{}, 2)
	memoryOnce  sync.Once
	memoryIsLow bool
)

func lowMemory() bool {
	memoryOnce.Do(func() { memoryIsLow = detectLowMemory() })
	return memoryIsLow
}

func currentParameters() passwordParameters {
	if lowMemory() {
		return passwordParameters{19456, 2, 2}
	}
	return passwordParameters{65536, 3, 2}
}

func calculate(ctx context.Context, password string, salt []byte, p passwordParameters) ([]byte, error) {
	select {
	case hashSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-hashSlots }()
	result := argon2.IDKey([]byte(password), salt, p.iterations, p.memory, p.parallel, 32)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// HashPassword 使用带参数的 PHC 格式，将来升级时仍能验证旧散列。
func HashPassword(ctx context.Context, password string) (string, error) {
	if n := utf8.RuneCountInString(password); n < 8 || n > 128 {
		return "", validation(map[string]string{"password": "length"})
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("password salt: %w", err)
	}
	p := currentParameters()
	value, err := calculate(ctx, password, salt, p)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", p.memory, p.iterations, p.parallel, enc.EncodeToString(salt), enc.EncodeToString(value)), nil
}

func verifyPassword(ctx context.Context, password, stored string) (bool, bool, error) {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false, false, fmt.Errorf("invalid password encoding")
	}
	var p passwordParameters
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memory, &p.iterations, &p.parallel); err != nil || p.memory < 8192 || p.memory > 262144 || p.iterations < 1 || p.iterations > 10 || p.parallel < 1 || p.parallel > 16 {
		return false, false, fmt.Errorf("invalid password parameters")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) != 16 {
		return false, false, fmt.Errorf("invalid password salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) != 32 {
		return false, false, fmt.Errorf("invalid password output")
	}
	actual, err := calculate(ctx, password, salt, p)
	if err != nil {
		return false, false, err
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1, p != currentParameters(), nil
}

func dummyPassword(ctx context.Context, password string) error {
	_, err := calculate(ctx, password, make([]byte, 16), currentParameters())
	return err
}
