package auth_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/long45343/TextCascade-Server/internal/auth"
)

func TestArgon2VerifyRejectsOutOfBoundsPHCWithoutPanic(t *testing.T) {
	hasher := auth.NewArgon2Hasher()
	cases := []string{
		"$argon2id$v=19$m=19456,t=2,p=256$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
		"$argon2id$v=19$m=19456,t=2,p=0$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
		"$argon2id$v=19$m=999999999,t=2,p=1$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
		"$argon2id$v=19$m=19456,t=0,p=1$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
		"$argon2id$v=19$m=19456,t=1000,p=1$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
		"$argon2id$v=19$m=19456,t=2,p=1$c2E$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
		"$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0$c2hvcnQ",
	}
	for _, encoded := range cases {
		assert.NotPanics(t, func() {
			assert.False(t, hasher.Verify("password123", encoded))
		}, encoded)
	}
}
