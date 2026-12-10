package bootstrap

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/radryc/monofs/pkg/pqcrypto"
)

func TestEnsurePQSecretsRoundTrip(t *testing.T) {
	t.Setenv("STRATA_SHARED_SECRETS_DIR", t.TempDir())
	keyHex := hex.EncodeToString(bytes.Repeat([]byte{0x42}, pqcrypto.DEKSize))

	first, err := EnsurePQSecrets(keyHex)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.KEMKeyJSON) == 0 || len(first.WrappedDEKB64) == 0 || len(first.VerifierJSON) == 0 || len(first.SignerJSON) == 0 {
		t.Fatalf("incomplete PQ bundle: %+v", first)
	}

	kem, err := pqcrypto.ParseKEMKeyJSON(first.KEMKeyJSON)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := pqcrypto.ParseWrappedDEKBase64(string(first.WrappedDEKB64))
	if err != nil {
		t.Fatal(err)
	}
	dek, err := kem.OpenDEK(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := hex.DecodeString(keyHex)
	if !bytes.Equal(dek, want) {
		t.Fatal("wrapped DEK did not unwrap to the configured archive key")
	}

	signer, err := pqcrypto.ParseSignerJSON(first.SignerJSON)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := signer.Sign("guardian-test", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := pqcrypto.ParseVerifierJSON(first.VerifierJSON)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.Verify("guardian-test", []byte("payload"), sig); err != nil {
		t.Fatalf("generated verifier rejected its signer: %v", err)
	}

	// Existing keys must be reused, not rotated.
	second, err := EnsurePQSecrets(keyHex)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.KEMKeyJSON, second.KEMKeyJSON) || !bytes.Equal(first.SignerJSON, second.SignerJSON) {
		t.Fatal("EnsurePQSecrets rotated existing keys")
	}
}

func TestComputeEnvIncludesPQ(t *testing.T) {
	t.Setenv("STRATA_SHARED_SECRETS_DIR", t.TempDir())
	keyHex := hex.EncodeToString(bytes.Repeat([]byte{0x11}, pqcrypto.DEKSize))
	t.Setenv("MONOFS_ENCRYPTION_KEY", keyHex)
	t.Setenv("STRATA_TLS_PQC", "")
	t.Setenv("MONOFS_TOKEN", "test-token")

	if _, err := EnsurePQSecrets(keyHex); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	env, err := ComputeEnv(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	if env["STRATA_TLS_PQC"] != "preferred" {
		t.Fatalf("STRATA_TLS_PQC = %q, want preferred", env["STRATA_TLS_PQC"])
	}
	for _, key := range []string{
		"MONOFS_PQ_KEM_KEY_B64",
		"MONOFS_PQ_WRAPPED_DEK_B64_DATA",
		"MONOFS_PQ_VERIFIER_B64",
		"MONOFS_PQ_CLIENT_SIGNING_B64",
	} {
		if env[key] == "" {
			t.Fatalf("%s is empty", key)
		}
	}
}
