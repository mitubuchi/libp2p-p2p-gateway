package util

import (
	"os"

	"github.com/libp2p/go-libp2p/core/crypto"
)

// LoadOrCreateKey loads an Ed25519 private key from path, or creates a new one.
func LoadOrCreateKey(path string) (crypto.PrivKey, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return crypto.UnmarshalPrivateKey(data)
	}
	if !os.IsNotExist(err) {
		return nil, err
	}

	priv, _, err := crypto.GenerateKeyPair(crypto.Ed25519, -1)
	if err != nil {
		return nil, err
	}

	encoded, err := crypto.MarshalPrivateKey(priv)
	if err != nil {
		return nil, err
	}

	if err := os.WriteFile(path, encoded, 0600); err != nil {
		return nil, err
	}
	return priv, nil
}
