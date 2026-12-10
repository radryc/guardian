package bootstrap

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/radryc/monofs/pkg/pqcrypto"
)

// PQSecrets is the post-quantum key bundle shared by the storage bootstrap and
// the Guardian shared partition.
type PQSecrets struct {
	KEMKeyJSON    []byte
	KEMPublicJSON []byte
	WrappedDEKB64 []byte
	SignerJSON    []byte
	PublicJSON    []byte
	VerifierJSON  []byte
}

func pqSecretsDir() string {
	return filepath.Join(sharedSecretsDir(), "pq")
}

// EnsurePQSecrets generates (or reuses) the ML-KEM/ML-DSA key bundle used by
// the MonoFS router, fetchers, and FUSE clients. It is idempotent: existing
// keys are never rotated implicitly, because that would make previously
// wrapped archive keys and verifier sets unreadable.
func EnsurePQSecrets(encKeyHex string) (PQSecrets, error) {
	if !isValidEncryptionKey(encKeyHex) {
		return PQSecrets{}, fmt.Errorf("pq secrets: MONOFS_ENCRYPTION_KEY must be 64 hex chars")
	}
	dir := pqSecretsDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return PQSecrets{}, fmt.Errorf("pq secrets: create %s: %w", dir, err)
	}

	kemPath := filepath.Join(dir, "at-rest.kem.json")
	var key *pqcrypto.KEMKeyPair
	if data, err := os.ReadFile(kemPath); err == nil {
		key, err = pqcrypto.ParseKEMKeyJSON(data)
		if err != nil {
			return PQSecrets{}, fmt.Errorf("pq secrets: parse %s: %w", kemPath, err)
		}
	} else if os.IsNotExist(err) {
		key, err = pqcrypto.GenerateKEMKeyPair("strata-at-rest")
		if err != nil {
			return PQSecrets{}, err
		}
		data, err := pqcrypto.KEMKeyJSON(key)
		if err != nil {
			return PQSecrets{}, err
		}
		if err := os.WriteFile(kemPath, data, 0600); err != nil {
			return PQSecrets{}, fmt.Errorf("pq secrets: write %s: %w", kemPath, err)
		}
	} else {
		return PQSecrets{}, fmt.Errorf("pq secrets: read %s: %w", kemPath, err)
	}

	pub, err := key.PublicKey()
	if err != nil {
		return PQSecrets{}, err
	}
	pubJSON, err := pqcrypto.KEMPublicKeyJSON(pub)
	if err != nil {
		return PQSecrets{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "at-rest.kem.pub.json"), pubJSON, 0644); err != nil {
		return PQSecrets{}, fmt.Errorf("pq secrets: write public kem: %w", err)
	}

	wrappedPath := filepath.Join(dir, "at-rest.dek.wrapped.b64")
	if _, err := os.Stat(wrappedPath); os.IsNotExist(err) {
		dek, err := hex.DecodeString(encKeyHex)
		if err != nil {
			return PQSecrets{}, fmt.Errorf("pq secrets: decode encryption key: %w", err)
		}
		wrapped, err := pub.SealDEK(dek)
		if err != nil {
			return PQSecrets{}, err
		}
		raw, err := wrapped.Bytes()
		if err != nil {
			return PQSecrets{}, err
		}
		encoded := base64.StdEncoding.EncodeToString(raw)
		if err := os.WriteFile(wrappedPath, []byte(encoded+"\n"), 0600); err != nil {
			return PQSecrets{}, fmt.Errorf("pq secrets: write wrapped dek: %w", err)
		}
	} else if err != nil {
		return PQSecrets{}, fmt.Errorf("pq secrets: stat wrapped dek: %w", err)
	}

	signerPath := filepath.Join(dir, "client-signing.json")
	var signer *pqcrypto.Signer
	if data, err := os.ReadFile(signerPath); err == nil {
		signer, err = pqcrypto.ParseSignerJSON(data)
		if err != nil {
			return PQSecrets{}, fmt.Errorf("pq secrets: parse %s: %w", signerPath, err)
		}
	} else if os.IsNotExist(err) {
		signer, err = pqcrypto.GenerateSigner("strata-client")
		if err != nil {
			return PQSecrets{}, err
		}
		data, err := pqcrypto.SignerJSON(signer)
		if err != nil {
			return PQSecrets{}, err
		}
		if err := os.WriteFile(signerPath, data, 0600); err != nil {
			return PQSecrets{}, fmt.Errorf("pq secrets: write %s: %w", signerPath, err)
		}
	} else {
		return PQSecrets{}, fmt.Errorf("pq secrets: read %s: %w", signerPath, err)
	}

	signerPub, err := signer.PublicKey()
	if err != nil {
		return PQSecrets{}, err
	}
	verifierJSON, err := pqcrypto.VerifierJSON(signerPub)
	if err != nil {
		return PQSecrets{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "verifier.json"), verifierJSON, 0644); err != nil {
		return PQSecrets{}, fmt.Errorf("pq secrets: write verifier: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "client.pub.json"), verifierJSON, 0644); err != nil {
		return PQSecrets{}, fmt.Errorf("pq secrets: write client public key: %w", err)
	}

	return readPQSecrets()
}

// readPQSecrets reads the generated bundle without creating anything. Missing
// files yield an empty bundle so ComputeEnv stays side-effect free in tests and
// dry runs.
func readPQSecrets() (PQSecrets, error) {
	dir := pqSecretsDir()
	read := func(name string) ([]byte, error) {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return data, nil
	}
	var out PQSecrets
	var err error
	if out.KEMKeyJSON, err = read("at-rest.kem.json"); err != nil {
		return out, err
	}
	if out.KEMPublicJSON, err = read("at-rest.kem.pub.json"); err != nil {
		return out, err
	}
	if out.WrappedDEKB64, err = read("at-rest.dek.wrapped.b64"); err != nil {
		return out, err
	}
	if out.SignerJSON, err = read("client-signing.json"); err != nil {
		return out, err
	}
	if out.PublicJSON, err = read("client.pub.json"); err != nil {
		return out, err
	}
	if out.VerifierJSON, err = read("verifier.json"); err != nil {
		return out, err
	}
	return out, nil
}
