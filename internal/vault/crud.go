package vault

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"github.com/ServerDeveloper9447/hushring/internal/crypto"
	"time"
)

var (
	ErrKeyExists   = errors.New("key already exists")
	ErrKeyNotFound = errors.New("key not found")
	ErrEmptySecret = errors.New("empty secret not allowed")
)

type exc interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func add(e exc, dek []byte, env, key string, value []byte) error {
	if len(value) == 0 {
		return ErrEmptySecret
	}
	ct, nonce, err := crypto.Encrypt(dek, value, secretAAD(env, key))
	if err != nil {
		return err
	}
	t := time.Now().Unix()
	res, err := e.Exec(
		`INSERT INTO secrets (env, key, ciphertext, nonce, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(env, key) DO NOTHING`,
		env, key, ct, nonce, t, t,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrKeyExists
	}
	return nil
}

func update(e exc, dek []byte, env, key string, value []byte) error {
	if len(value) == 0 {
		return ErrEmptySecret
	}
	ct, nonce, err := crypto.Encrypt(dek, value, secretAAD(env, key))
	if err != nil {
		return err
	}
	t := time.Now().Unix()
	res, err := e.Exec(
		`UPDATE secrets
		SET ciphertext = ?, nonce = ?, updated_at = ?
		WHERE env = ? AND key = ?`,
		ct, nonce, t, env, key,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrKeyNotFound
	}
	return nil
}

func set(e exc, dek []byte, env, key string, value []byte) error {
	if len(value) == 0 {
		return ErrEmptySecret
	}
	ct, nonce, err := crypto.Encrypt(dek, value, secretAAD(env, key))
	if err != nil {
		return err
	}
	t := time.Now().Unix()
	_, err = e.Exec(
		`INSERT INTO secrets (env, key, ciphertext, nonce, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(env, key) DO UPDATE SET ciphertext = excluded.ciphertext, nonce = excluded.nonce, updated_at = excluded.updated_at`,
		env, key, ct, nonce, t, t,
	)
	return err
}

// named deletex so it doesnt conflict with inbuilt delete
func deletex(e exc, env, key string) error {
	r, err := e.Exec(
		`DELETE FROM secrets
		WHERE env = ? AND key = ?`,
		env, key,
	)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrKeyNotFound
	}
	return nil
}

func (v *Vault) Add(dek []byte, env, key string, value []byte) error {
	return add(v.db, dek, env, key, value)
}

func (v *Vault) Update(dek []byte, env, key string, value []byte) error {
	return update(v.db, dek, env, key, value)
}

func (v *Vault) Set(dek []byte, env, key string, value []byte) error {
	return set(v.db, dek, env, key, value)
}

func (v *Vault) Delete(env, key string) error {
	return deletex(v.db, env, key)
}

func AddTx(tx *sql.Tx, dek []byte, env, key string, value []byte) error {
	return add(tx, dek, env, key, value)
}

func UpdateTx(tx *sql.Tx, dek []byte, env, key string, value []byte) error {
	return update(tx, dek, env, key, value)
}

func SetTx(tx *sql.Tx, dek []byte, env, key string, value []byte) error {
	return set(tx, dek, env, key, value)
}

func DeleteTx(tx *sql.Tx, env, key string) error {
	return deletex(tx, env, key)
}

func (v *Vault) Get(dek []byte, env, key string) ([]byte, error) {
	var ct, nonce []byte
	err := v.db.QueryRow(
		`SELECT ciphertext, nonce
		FROM secrets
		WHERE env = ? AND key = ?`,
		env, key,
	).Scan(&ct, &nonce)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrKeyNotFound
		}
		return nil, err
	}
	val, err := crypto.Decrypt(dek, ct, nonce, secretAAD(env, key))
	if err != nil {
		return nil, err
	}
	return val, nil
}

func (v *Vault) ListEnvs() ([]string, error) {
	r, err := v.db.Query(
		`SELECT DISTINCT env FROM secrets ORDER BY env`,
	)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var envs []string
	for r.Next() {
		var env string
		if err = r.Scan(&env); err != nil {
			return nil, err
		}
		envs = append(envs, env)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return envs, nil
}

func (v *Vault) ListKeys(env string) ([]SecretEntry, error) {
	r, err := v.db.Query(
		`SELECT env, key, created_at, updated_at
		FROM secrets
		WHERE env = ?
		ORDER BY key`, env,
	)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var keys []SecretEntry
	for r.Next() {
		var key SecretEntry
		if err = r.Scan(&key.Env, &key.Key, &key.CreatedAt, &key.UpdatedAt); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return keys, nil
}

func (v *Vault) WithTx(fn func(tx *sql.Tx) error) error {
	tx, err := v.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (v *Vault) GetEnv(dek []byte, env string) (map[string][]byte, error) {
	res, err := v.db.Query("SELECT key, ciphertext, nonce FROM secrets WHERE env = ? ORDER BY key", env)
	if err != nil {
		return nil, err
	}
	defer res.Close()
	mapping := make(map[string][]byte)
	ok := false
	defer func() {
		if !ok {
			for _, v := range mapping {
				crypto.Zero(v)
			}
		}
	}()
	for res.Next() {
		var k string
		var ct, nonce []byte
		if err := res.Scan(&k, &ct, &nonce); err != nil {
			return nil, err
		}
		v, err := crypto.Decrypt(dek, ct, nonce, secretAAD(env, k))
		if err != nil {
			return nil, err
		}
		mapping[k] = v
	}
	if err := res.Err(); err != nil {
		return nil, err
	}
	ok = true
	return mapping, nil
}

func secretAAD(env, key string) []byte {
	b := make([]byte, 0, 8+len(env)+len(key))
	b = binary.BigEndian.AppendUint32(b, uint32(len(env)))
	b = append(b, env...)
	b = binary.BigEndian.AppendUint32(b, uint32(len(key)))
	b = append(b, key...)
	return b
}
