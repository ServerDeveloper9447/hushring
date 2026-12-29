package apply

import (
	"database/sql"
	"fmt"
	"github.com/ServerDeveloper9447/hushring/internal/config"
	"github.com/ServerDeveloper9447/hushring/internal/vault"
)

type Result struct {
	Added   int
	Updated int
	Set     int
	Deleted int
}

func Execute(v *vault.Vault, dek []byte, env string, directives []Directive) (Result, error) {
	if err := config.ValidateName(env); err != nil {
		return Result{}, err
	}
	if len(directives) == 0 {
		return Result{}, nil
	}
	var r Result
	err := v.WithTx(func(tx *sql.Tx) error {
		for i, d := range directives {
			if err := config.ValidateName(d.Key); err != nil {
				return fmt.Errorf("directive %d (%s): %w", i+1, d.Key, err)
			}
			var err error
			switch d.Command {
			case ADD:
				err = vault.AddTx(tx, dek, env, d.Key, []byte(d.Value))
				r.Added++
			case UPDATE:
				err = vault.UpdateTx(tx, dek, env, d.Key, []byte(d.Value))
				r.Updated++
			case DELETE:
				err = vault.DeleteTx(tx, env, d.Key)
				r.Deleted++
			case SET:
				err = vault.SetTx(tx, dek, env, d.Key, []byte(d.Value))
				r.Set++
			default:
				return fmt.Errorf("directive %d: unknown command %d", i+1, d.Command)
			}
			if err != nil {
				return fmt.Errorf("directive %d (%s): %w", i+1, d.Key, err)
			}
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return r, nil
}
