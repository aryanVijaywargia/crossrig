package keys

import (
	"context"
	"errors"
	"log/slog"
	"strings"
)

// StoredKey is an API key that the user gave to Crossrig for one purpose, such as for their coding agent.
type StoredKey struct {
	keys  *keyStore
	entry string
}

// New returns the key with this name. file is the credentials file.
func New(file, name string) *StoredKey {
	return &StoredKey{keys: newKeyStore(file), entry: name}
}

// Get returns the key, or "" without one. A key in a keychain that refuses access counts as none, so that the user
// can go on without it.
func (k *StoredKey) Get(context.Context) (string, error) {
	key, err := k.keys.get(k.entry)
	if errors.Is(err, ErrKeychain) {
		slog.Warn("the keychain refused a key", "name", k.entry, "err", err)
		return "", nil
	}
	return key, err
}

// Last4 returns the end of the key for the user to recognize it, or "".
func (k *StoredKey) Last4(ctx context.Context) (string, error) {
	key, err := k.Get(ctx)
	return last4(key), err
}

// Set stores the key, or deletes it when it is "".
func (k *StoredKey) Set(ctx context.Context, key string) error {
	if key = strings.TrimSpace(key); key == "" {
		return k.keys.delete(ctx, k.entry)
	}
	return k.keys.set(ctx, k.entry, key)
}
