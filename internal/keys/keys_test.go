package keys

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"

	"github.com/aryanvijaywargia/crossrig/internal/filelock"
)

// TestMain swaps the OS keychain for go-keyring's in-memory mock: no test reads or
// writes the real keychain.
func TestMain(m *testing.M) {
	keyring.MockInit()
	os.Exit(m.Run())
}

// The file comes before the keychain: it holds a key only when the keychain refused
// the last set, so an older key may still sit in the keychain.
func TestKeysLookInTheFileThenTheKeychain(t *testing.T) {
	keyring.MockInit()
	file := filepath.Join(t.TempDir(), "credentials.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"anthropic":"sk-ant-file"}`), 0o600))
	require.NoError(t, keyring.Set("crossrig", "anthropic", "sk-ant-keychain-old"))
	require.NoError(t, keyring.Set("crossrig", "openai", "sk-keychain"))
	keys := newKeyStore(file)
	for entry, want := range map[string]string{"openai": "sk-keychain", "anthropic": "sk-ant-file", "mistral": ""} {
		key, err := keys.get(entry)
		require.NoError(t, err)
		assert.Equal(t, want, key, entry)
	}
}

func TestKeysStoreInTheKeychain(t *testing.T) {
	keyring.MockInit()
	file := filepath.Join(t.TempDir(), "credentials.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"anthropic":"sk-ant-old"}`), 0o600))
	keys := newKeyStore(file)

	require.NoError(t, keys.set(t.Context(), "anthropic", "sk-ant-new"))
	stored, err := keyring.Get("crossrig", "anthropic")
	require.NoError(t, err)
	assert.Equal(t, "sk-ant-new", stored)
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.JSONEq(t, `{"anthropic":""}`, string(data), "a note takes the place of the old key")

	require.NoError(t, keys.delete(t.Context(), "anthropic"))
	_, err = keyring.Get("crossrig", "anthropic")
	require.ErrorIs(t, err, keyring.ErrNotFound)
	key, err := keys.get("anthropic")
	require.NoError(t, err)
	assert.Empty(t, key)
}

// Where no keychain exists, the key goes to the file with mode 0600, in a directory
// with mode 0700.
func TestKeysFallBackToTheFileWithoutAKeychain(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	t.Cleanup(keyring.MockInit)
	file := filepath.Join(t.TempDir(), "home", ".crossrig", "credentials.json")
	keys := newKeyStore(file)

	require.NoError(t, keys.set(t.Context(), "openrouter", "sk-or-v1-abc"))
	require.NoError(t, keys.set(t.Context(), "openai", "sk-proj-abc"))

	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	dirInfo, err := os.Stat(filepath.Dir(file))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

	key, err := keys.get("openrouter")
	require.NoError(t, err)
	assert.Equal(t, "sk-or-v1-abc", key)

	require.NoError(t, keys.delete(t.Context(), "openrouter"))
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.JSONEq(t, `{"openai":"sk-proj-abc"}`, string(data))
}

// An old key that stays in the file would win over a new one in the keychain, so a set that
// cannot remove it puts the keychain back.
func TestKeysSetChangesNothingWhenTheFileStays(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs a directory that the test user cannot write")
	}
	for name, old := range map[string]string{"no key in the keychain": "", "a key in the keychain": "sk-ant-keychain"} {
		t.Run(name, func(t *testing.T) {
			keyring.MockInit()
			if old != "" {
				require.NoError(t, keyring.Set("crossrig", "anthropic", old))
			}
			// The directory takes no new file, so the old key stays.
			dir := t.TempDir()
			file := filepath.Join(dir, "credentials.json")
			require.NoError(t, os.WriteFile(file, []byte(`{"anthropic":"sk-ant-file"}`), 0o600))
			require.NoError(t, os.WriteFile(file+".lock", nil, 0o600))
			require.NoError(t, os.Chmod(dir, 0o500))
			t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) })

			err := newKeyStore(file).set(t.Context(), "anthropic", "sk-ant-new")
			require.ErrorContains(t, err, "credentials file")
			stored, err := keyring.Get("crossrig", "anthropic")
			if old == "" {
				require.ErrorIs(t, err, keyring.ErrNotFound)
			}
			assert.Equal(t, old, stored)
		})
	}
}

// Without a keychain, delete works also when no key is stored anywhere.
func TestKeysDeleteNothingWithoutAKeychain(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	t.Cleanup(keyring.MockInit)
	require.NoError(t, newKeyStore(filepath.Join(t.TempDir(), "credentials.json")).delete(t.Context(), "anthropic"))
}

// A locked keychain keeps the key, and the file keeps its note, so each delete fails until the
// user unlocks the keychain.
func TestKeysOfALockedKeychain(t *testing.T) {
	keyring.MockInitWithError(errors.New("locked"))
	t.Cleanup(keyring.MockInit)
	file := filepath.Join(t.TempDir(), "credentials.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"openai":""}`), 0o600))
	keys := newKeyStore(file)
	for range 2 {
		require.ErrorIs(t, keys.delete(t.Context(), "openai"), ErrKeychain)
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.JSONEq(t, `{"openai":""}`, string(data))
	}
	_, err := keys.get("openai")
	require.ErrorIs(t, err, ErrKeychain)

	keyring.MockInit()
	require.NoError(t, keyring.Set("crossrig", "openai", "sk-keychain"))
	require.NoError(t, keys.delete(t.Context(), "openai"))
	_, err = keyring.Get("crossrig", "openai")
	require.ErrorIs(t, err, keyring.ErrNotFound)
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(data))
}

// Two servers on one CROSSRIG_HOME have a keyStore each.
func TestKeysOfTwoServersKeepEachOther(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	t.Cleanup(keyring.MockInit)
	file := filepath.Join(t.TempDir(), "credentials.json")
	const each = 25
	var wg sync.WaitGroup
	for server := range 2 {
		keys := newKeyStore(file)
		wg.Go(func() {
			for i := range each {
				assert.NoError(t, keys.set(t.Context(), fmt.Sprintf("%d-%d", server, i), "key"))
			}
		})
	}
	wg.Wait()
	saved, err := newKeyStore(file).readFile()
	require.NoError(t, err)
	assert.Len(t, saved, 2*each)
}

// A read does not wait for a process that changes the keys, such as one whose keychain asks
// the user for a password.
func TestKeysReadWhileAnotherProcessChangesThem(t *testing.T) {
	keyring.MockInit()
	file := filepath.Join(t.TempDir(), "credentials.json")
	require.NoError(t, keyring.Set("crossrig", "openai", "sk-keychain"))
	unlock, err := filelock.TryLock(file + ".lock")
	require.NoError(t, err)
	keys := newKeyStore(file)
	key, err := keys.get("openai")
	require.NoError(t, err)
	assert.Equal(t, "sk-keychain", key)
	assert.NoFileExists(t, file)

	unlock()
	_, err = keys.get("openai")
	require.NoError(t, err)
	assert.FileExists(t, file)
}

func TestKeysReadAFileThatHoldsNull(t *testing.T) {
	keyring.MockInit()
	file := filepath.Join(t.TempDir(), "credentials.json")
	require.NoError(t, os.WriteFile(file, []byte("null"), 0o600))
	require.NoError(t, keyring.Set("crossrig", "openai", "sk-keychain"))
	key, err := newKeyStore(file).get("openai")
	require.NoError(t, err)
	assert.Equal(t, "sk-keychain", key)
}
