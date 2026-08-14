package secrets_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/secrets"
	"github.com/leonnonnast/osint-case-manager/internal/store/sqlite"
)

// testKey is a 32-byte master key used by tests. The exact value
// does not matter as long as it is consistent and long enough.
var testKey = bytes.Repeat([]byte("k"), 32)

// openTestDB returns a freshly migrated SQLite database.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "secrets.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := migrate.Run(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// newTestStore wires a store to a fresh DB and the canonical test key.
func newTestStore(t *testing.T) *secrets.SQLiteStore {
	t.Helper()
	db := openTestDB(t)
	store, err := secrets.NewSQLiteStore(db, secrets.MasterKey(testKey))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	return store
}

// TestNewMasterKeyLength checks the minimum-key-length contract.
func TestNewMasterKeyLength(t *testing.T) {
	if _, err := secrets.NewMasterKey([]byte("short")); !errors.Is(err, secrets.ErrInvalidMasterKey) {
		t.Errorf("expected ErrInvalidMasterKey for short key, got %v", err)
	}
	if _, err := secrets.NewMasterKey(testKey); err != nil {
		t.Errorf("expected no error for 32-byte key, got %v", err)
	}
}

// TestMasterKeyFromEnv confirms the env-driven constructor.
func TestMasterKeyFromEnv(t *testing.T) {
	restore := secrets.SetLookupEnv(nil)
	t.Cleanup(func() { secrets.SetLookupEnv(restore) })

	// Empty env -> error.
	secrets.SetLookupEnv(func(string) (string, bool) { return "", false })
	if _, err := secrets.MasterKeyFromEnv("NOPE"); !errors.Is(err, secrets.ErrInvalidMasterKey) {
		t.Errorf("empty env: want ErrInvalidMasterKey, got %v", err)
	}

	// Too short -> error.
	secrets.SetLookupEnv(func(string) (string, bool) { return "short", true })
	if _, err := secrets.MasterKeyFromEnv("NOPE"); !errors.Is(err, secrets.ErrInvalidMasterKey) {
		t.Errorf("short env: want ErrInvalidMasterKey, got %v", err)
	}

	// Long enough -> no error.
	secrets.SetLookupEnv(func(string) (string, bool) { return string(testKey), true })
	got, err := secrets.MasterKeyFromEnv("NOPE")
	if err != nil {
		t.Fatalf("good env: unexpected error %v", err)
	}
	if !bytes.Equal(got, testKey) {
		t.Errorf("MasterKey roundtrip mismatch")
	}
}

// TestEncryptDecryptRoundtrip covers the symmetric path.
func TestEncryptDecryptRoundtrip(t *testing.T) {
	for _, plaintext := range [][]byte{
		[]byte("hello"),
		[]byte(""),
		[]byte(strings.Repeat("a", 10000)),
		[]byte("\x00\x01\x02unicode: \u2603 newline\n"),
	} {
		blob, err := secrets.Encrypt(secrets.MasterKey(testKey), plaintext)
		if err != nil {
			t.Fatalf("Encrypt(%d bytes): %v", len(plaintext), err)
		}
		got, err := secrets.Decrypt(secrets.MasterKey(testKey), blob)
		if err != nil {
			t.Fatalf("Decrypt(%d bytes): %v", len(blob), err)
		}
		if !bytes.Equal(got, plaintext) {
			t.Errorf("roundtrip mismatch: got %q want %q", got, plaintext)
		}
	}
}

// TestEncryptNonceUniqueness proves the nonce is fresh per call,
// so two writes of the same value produce different ciphertexts.
func TestEncryptNonceUniqueness(t *testing.T) {
	a, err := secrets.Encrypt(secrets.MasterKey(testKey), []byte("same"))
	if err != nil {
		t.Fatalf("Encrypt a: %v", err)
	}
	b, err := secrets.Encrypt(secrets.MasterKey(testKey), []byte("same"))
	if err != nil {
		t.Fatalf("Encrypt b: %v", err)
	}
	if bytes.Equal(a, b) {
		t.Errorf("expected different ciphertexts for the same plaintext, got identical blobs")
	}
}

// TestDecryptWrongKey confirms AES-GCM authentication surfaces as
// ErrDecrypt when the key does not match the one used to encrypt.
func TestDecryptWrongKey(t *testing.T) {
	blob, err := secrets.Encrypt(secrets.MasterKey(testKey), []byte("top secret"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	wrong := bytes.Repeat([]byte("w"), 32)
	if _, err := secrets.Decrypt(secrets.MasterKey(wrong), blob); !errors.Is(err, secrets.ErrDecrypt) {
		t.Errorf("wrong key: want ErrDecrypt, got %v", err)
	}
}

// TestDecryptTamperedBlob covers a tampered ciphertext.
func TestDecryptTamperedBlob(t *testing.T) {
	blob, err := secrets.Encrypt(secrets.MasterKey(testKey), []byte("top secret"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	// Flip a byte in the ciphertext region.
	blob[len(blob)-1] ^= 0x01
	if _, err := secrets.Decrypt(secrets.MasterKey(testKey), blob); !errors.Is(err, secrets.ErrDecrypt) {
		t.Errorf("tampered blob: want ErrDecrypt, got %v", err)
	}
}

// TestDecryptShortBlob rejects truncated input.
func TestDecryptShortBlob(t *testing.T) {
	if _, err := secrets.Decrypt(secrets.MasterKey(testKey), []byte{1, 2, 3}); !errors.Is(err, secrets.ErrDecrypt) {
		t.Errorf("short blob: want ErrDecrypt, got %v", err)
	}
}

// TestSQLiteStoreRoundtrip covers Set / Get / List end-to-end.
func TestSQLiteStoreRoundtrip(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	cases := []struct {
		name, value string
	}{
		{"alpha", "first"},
		{"beta", ""},
		{"gamma", strings.Repeat("x", 4096)},
		{"delta", "unicode \u2603 and newline\n"},
	}
	for _, c := range cases {
		if err := store.Set(ctx, c.name, c.value); err != nil {
			t.Fatalf("Set %q: %v", c.name, err)
		}
	}

	names, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	wantNames := []string{"alpha", "beta", "delta", "gamma"}
	if len(names) != len(wantNames) {
		t.Errorf("List len = %d, want %d", len(names), len(wantNames))
	}
	for i, n := range wantNames {
		if i >= len(names) || names[i] != n {
			t.Errorf("List[%d] = %q, want %q", i, n, names[i])
		}
	}

	for _, c := range cases {
		got, err := store.Get(ctx, c.name)
		if err != nil {
			t.Errorf("Get %q: %v", c.name, err)
			continue
		}
		if got != c.value {
			t.Errorf("Get %q = %q, want %q", c.name, got, c.value)
		}
	}
}

// TestSQLiteStoreNoPlaintextLeak inspects the raw row and asserts
// the plaintext is not present in the stored bytes. The two-step
// shape (write through the store, read through a fresh DB handle)
// exercises the same code path the production process would take
// after a restart.
func TestSQLiteStoreNoPlaintextLeak(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "leak.db")

	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrate.Run(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	store, err := secrets.NewSQLiteStore(db, secrets.MasterKey(testKey))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}

	const name = "leak"
	const value = "PII: this must not be on disk in cleartext"
	if err := store.Set(context.Background(), name, value); err != nil {
		t.Fatalf("Set: %v", err)
	}
	_ = db.Close()

	db2, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db2.Close()

	row := db2.QueryRowContext(context.Background(), `SELECT encrypted_value FROM secrets WHERE name = ?`, name)
	var blob []byte
	if err := row.Scan(&blob); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if bytes.Contains(blob, []byte(value)) {
		t.Errorf("plaintext value present in stored ciphertext")
	}
}

// TestSQLiteStoreGetNotFound covers the error path.
func TestSQLiteStoreGetNotFound(t *testing.T) {
	store := newTestStore(t)
	_, err := store.Get(context.Background(), "missing")
	if !errors.Is(err, secrets.ErrSecretNotFound) {
		t.Errorf("want ErrSecretNotFound, got %v", err)
	}
}

// TestSQLiteStoreGetEmptyName guards against accidental "fetch
// the first row" behaviour.
func TestSQLiteStoreGetEmptyName(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Get(context.Background(), ""); err == nil {
		t.Errorf("expected error for empty name, got nil")
	}
}

// TestSQLiteStoreConcurrentSetGet exercises the race detector on
// parallel Set / Get / List calls.
func TestSQLiteStoreConcurrentSetGet(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	const workers = 8
	const writes = 25
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < writes; i++ {
				name := "w" + string(rune('A'+worker)) + "_" + string(rune('a'+i))
				_ = store.Set(ctx, name, "v")
				_, _ = store.Get(ctx, name)
				_, _ = store.List(ctx)
			}
		}(w)
	}
	wg.Wait()
}

// TestSQLiteStoreOverwrite confirms that Set is upsert.
func TestSQLiteStoreOverwrite(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.Set(ctx, "k", "v1"); err != nil {
		t.Fatalf("Set v1: %v", err)
	}
	if err := store.Set(ctx, "k", "v2"); err != nil {
		t.Fatalf("Set v2: %v", err)
	}
	got, err := store.Get(ctx, "k")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != "v2" {
		t.Errorf("after overwrite: got %q, want v2", got)
	}
}

// TestSQLiteStoreRejectsShortKey covers the constructor guard.
func TestSQLiteStoreRejectsShortKey(t *testing.T) {
	db := openTestDB(t)
	if _, err := secrets.NewSQLiteStore(db, secrets.MasterKey([]byte("short"))); !errors.Is(err, secrets.ErrInvalidMasterKey) {
		t.Errorf("short key: want ErrInvalidMasterKey, got %v", err)
	}
	if _, err := secrets.NewSQLiteStore(nil, secrets.MasterKey(testKey)); err == nil {
		t.Errorf("nil db: want error, got nil")
	}
}
