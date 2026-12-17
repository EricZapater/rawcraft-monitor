package shared

import (
	"testing"
)

func TestEncryptAndDecryptString(t *testing.T) {
	t.Setenv("ENCRYPTION_KEY", "test-secret-key-for-cloud-providers")

	original := `{"account_id":"acc_123456","api_token":"cf_secret_token_987654"}`
	encrypted, err := EncryptString(original)
	if err != nil {
		t.Fatalf("EncryptString ha fallat: %v", err)
	}
	if encrypted == original || encrypted == "" {
		t.Fatalf("el text xifrat no pot coincidir amb el pla")
	}

	decrypted, err := DecryptString(encrypted)
	if err != nil {
		t.Fatalf("DecryptString ha fallat: %v", err)
	}
	if decrypted != original {
		t.Fatalf("s'esperava %q, s'ha obtingut %q", original, decrypted)
	}

	// Verificar que dades manipulades es rebutgen
	tampered := encrypted[:len(encrypted)-4] + "AAAA"
	if _, err := DecryptString(tampered); err == nil {
		t.Fatalf("DecryptString havia de rebutjar dades manipulades")
	}
}
