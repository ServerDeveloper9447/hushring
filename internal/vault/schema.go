package vault

const FormatVersion = "1"

type SecretEntry struct {
	Env       string
	Key       string
	CreatedAt int64
	UpdatedAt int64
}

const SchemaSQL = `
CREATE TABLE IF NOT EXISTS meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS key_slots (
	name TEXT PRIMARY KEY,
	wrapped_dek BLOB NOT NULL,
	nonce BLOB NOT NULL,
	salt BLOB NOT NULL,
	argon_time INTEGER NOT NULL,
	argon_memory INTEGER NOT NULL,
	argon_threads INTEGER NOT NULL,
	argon_key_len INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS secrets (
	env TEXT NOT NULL,
	key TEXT NOT NULL,
	ciphertext BLOB NOT NULL,
	nonce BLOB NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (env, key)
);
`
