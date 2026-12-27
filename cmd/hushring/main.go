package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"hushring/v1/internal/apply"
	"hushring/v1/internal/config"
	"hushring/v1/internal/crypto"
	"hushring/v1/internal/envfile"
	"hushring/v1/internal/protocol"
	"hushring/v1/internal/unlock"
	"hushring/v1/internal/vault"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"
)

const VERSION = "1.0.0"

var (
	boldWhite  = color.New(color.FgWhite, color.Bold).SprintFunc()
	boldRedf   = color.New(color.FgRed, color.Bold).PrintfFunc()
	boldGreen  = color.New(color.FgGreen, color.Bold).SprintFunc()
	boldGreenf = color.New(color.FgGreen, color.Bold).PrintfFunc()
	italic     = color.New(color.Italic).SprintFunc()
)

func unlockVault(cfg config.Config, proj string) (*vault.Vault, []byte, error) {
	ok := false
	v, err := vault.Open(cfg.VaultDir, proj)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if !ok {
			v.Close()
		}
	}()
	daily, err := unlock.ResolveKey(cfg, proj)
	if err != nil {
		return nil, nil, err
	}
	defer crypto.Zero(daily)
	slot, err := v.GetSlot(crypto.DailySlot)
	if err != nil {
		return nil, nil, err
	}
	dek, err := crypto.UnwrapDEK(slot, daily)
	if err != nil {
		return nil, nil, err
	}
	ok = true
	return v, dek, nil
}

func readSec(cmd *cobra.Command) ([]byte, error) {
	flag, err := cmd.Flags().GetBool("stdin")
	if err != nil {
		return nil, err
	}
	if flag {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, err
		}
		return bytes.TrimRight(b, "\r\n"), nil
	}
	return unlock.PromptPass("Enter secret (does not writeback): ")
}

func readerSHA256(r io.Reader) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func fileSHA256(path string) ([sha256.Size]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer f.Close()
	return readerSHA256(f)
}

func printKeyTable(header string, keys []vault.SecretEntry) {
	fmt.Println(header)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "Key\tCreated At\tUpdated At")
	fmt.Fprintln(w, "---\t----------\t----------")
	for _, k := range keys {
		c := time.Unix(k.CreatedAt, 0)
		u := time.Unix(k.UpdatedAt, 0)
		fmt.Fprintf(w, "%s\t%s\t%s\n", k.Key, c.Format("02-Jan-2006 15:04:05"), u.Format("02-Jan-2006 15:04:05"))
	}
	w.Flush()
	fmt.Println()
}

func createVault(cfg config.Config, proj string, wantDEK bool) (*vault.Vault, []byte, string, func(), func(), error) {
	vaultPath, err := config.VaultPath(cfg.VaultDir, proj)
	if err != nil {
		return nil, nil, "", nil, nil, err
	}

	genDaily := false
	var (
		daily []byte
		xerr  error
	)
	if cfg.UnlockMode == config.UnlockModeAuto && !cfg.RequirePassphrase {
		daily, xerr = unlock.ResolveAutoKey(cfg)
	} else {
		daily, xerr = unlock.ResolveKey(cfg, proj)
	}
	if errors.Is(xerr, unlock.ErrNoKeySource) ||
		(cfg.UnlockMode == config.UnlockModeKeyring && errors.Is(xerr, keyring.ErrNotFound)) ||
		(cfg.UnlockMode == config.UnlockModeKeyfile && errors.Is(xerr, os.ErrNotExist)) {
		if cfg.RequirePassphrase || cfg.UnlockMode == config.UnlockModePrompt {
			return nil, nil, "", nil, nil, xerr
		}
		if cfg.UnlockMode == config.UnlockModeEnv {
			envName := cfg.MasterKeyEnv
			if envName == "" {
				envName = "HUSHRING_MASTER_KEY"
			}
			return nil, nil, "", nil, nil, fmt.Errorf("unlock_mode is %q but %s is not set; set it before running init", cfg.UnlockMode, envName)
		}
		raw, err := crypto.GenerateDEK()
		if err != nil {
			return nil, nil, "", nil, nil, err
		}
		defer crypto.Zero(raw)
		daily = []byte(base64.StdEncoding.EncodeToString(raw))
		genDaily = true
	} else if xerr != nil {
		return nil, nil, "", nil, nil, xerr
	}
	defer crypto.Zero(daily)

	var (
		savedKeyring bool
		savedKeyfile string
		created      bool
		v            *vault.Vault
		ok           bool
	)
	rollback := func() {
		if created {
			_ = os.Remove(vaultPath)
		}
		if savedKeyring {
			_ = unlock.Delete(unlock.DefKeyring)
		}
		if savedKeyfile != "" {
			_ = os.Remove(savedKeyfile)
		}
	}
	defer func() {
		if ok {
			return
		}
		if v != nil {
			v.Close()
		}
		rollback()
	}()

	if genDaily {
		useKeyfile := cfg.UnlockMode == config.UnlockModeKeyfile
		if cfg.UnlockMode == config.UnlockModeKeyring || cfg.UnlockMode == config.UnlockModeAuto {
			if unlock.Available() {
				if err := unlock.Set(unlock.DefKeyring, daily); err == nil {
					savedKeyring = true
				} else if cfg.UnlockMode == config.UnlockModeKeyring {
					return nil, nil, "", nil, nil, fmt.Errorf("save daily key to OS keyring: %w", err)
				}
			} else if cfg.UnlockMode == config.UnlockModeKeyring {
				return nil, nil, "", nil, nil, errors.New("unlock_mode is keyring, but OS keyring is unavailable")
			}
			if !savedKeyring {
				useKeyfile = true
			}
		}
		if useKeyfile {
			kf := cfg.KeyfilePath
			if kf == "" {
				var err error
				kf, err = config.DefaultKeyfilePath()
				if err != nil {
					return nil, nil, "", nil, nil, err
				}
			}
			if err := os.MkdirAll(filepath.Dir(kf), 0o700); err != nil {
				return nil, nil, "", nil, nil, err
			}
			f, err := os.OpenFile(kf, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o400)
			if err != nil {
				return nil, nil, "", nil, nil, fmt.Errorf("create keyfile %s: %w", kf, err)
			}
			if _, err := f.Write(daily); err != nil {
				f.Close()
				os.Remove(kf)
				return nil, nil, "", nil, nil, err
			}
			if err := f.Close(); err != nil {
				os.Remove(kf)
				return nil, nil, "", nil, nil, err
			}
			savedKeyfile = kf
			cfg.KeyfilePath = kf
		}
	}

	recKey, err := crypto.GenerateRecoveryKey()
	if err != nil {
		return nil, nil, "", nil, nil, err
	}
	recb := []byte(recKey)
	defer crypto.Zero(recb)

	v, created, err = vault.Init(cfg.VaultDir, proj, daily, recb)
	if err != nil {
		return nil, nil, "", nil, nil, err
	}
	if !created {
		return nil, nil, "", nil, nil, fmt.Errorf("project %q already exists at %s", proj, vaultPath)
	}
	var dek []byte
	if wantDEK {
		slot, err := v.GetSlot(crypto.DailySlot)
		if err != nil {
			return nil, nil, "", nil, nil, err
		}
		dek, err = crypto.UnwrapDEK(slot, daily)
		if err != nil {
			return nil, nil, "", nil, nil, err
		}
	}

	commit := func() {
		if savedKeyfile != "" {
			if err := config.Save(cfg); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not save config: %v\n", err)
			}
		} else if cfgPath, err := config.ConfigPath(); err == nil {
			if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
				if err := config.Save(cfg); err != nil {
					fmt.Fprintf(os.Stderr, "warning: could not save config: %v\n", err)
				}
			}
		}
		if savedKeyring {
			fmt.Println("Daily key saved to OS keyring.")
		} else if savedKeyfile != "" {
			fmt.Printf("Daily key saved to %s (0400).\n", savedKeyfile)
		}
	}

	ok = true
	return v, dek, recKey, commit, rollback, nil
}

func importBackup(cfg config.Config, v *vault.Vault, proj string, exists bool, envs []string, keysByEnv map[string][]vault.SecretEntry, recv []byte) (int, string, error) {
	recslot, err := v.GetSlot(crypto.RecoverySlot)
	if err != nil {
		return 0, "", err
	}
	srcdek, err := crypto.UnwrapDEK(recslot, recv)
	if err != nil {
		return 0, "", errors.New("invalid recovery key for backup")
	}
	defer crypto.Zero(srcdek)

	var (
		dv       *vault.Vault
		dstdek   []byte
		newrec   string
		commit   func()
		rollback func()
		done     bool
	)
	if exists {
		dv, dstdek, err = unlockVault(cfg, proj)
	} else {
		dv, dstdek, newrec, commit, rollback, err = createVault(cfg, proj, true)
	}
	if err != nil {
		return 0, "", err
	}
	defer func() {
		crypto.Zero(dstdek)
		dv.Close()
		if !done && rollback != nil {
			rollback()
		}
	}()

	count := 0
	err = dv.WithTx(func(tx *sql.Tx) error {
		for _, e := range envs {
			for _, k := range keysByEnv[e] {
				plain, err := v.Get(srcdek, e, k.Key)
				if err != nil {
					return err
				}
				err = vault.SetTx(tx, dstdek, e, k.Key, plain)
				crypto.Zero(plain)
				if err != nil {
					return err
				}
				count++
			}
		}
		return nil
	})
	if err != nil {
		return 0, "", err
	}
	done = true
	if commit != nil {
		commit()
	}
	return count, newrec, nil
}

func main() {
	if len(os.Args[1:]) == 0 {
		path, err := exec.LookPath("hushring-gui")
		if err != nil {
			fmt.Println("hushring-gui not found on PATH. Run this command with --help to see all commands.")
			os.Exit(1)
		}
		cmd := exec.Command(path)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		setDetached(cmd)
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "Cannot launch hushring-gui: %v\n", err)
			os.Exit(1)
		}
		if err = cmd.Process.Release(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Cannot load config: %v\n", err)
		os.Exit(1)
	}
	root := &cobra.Command{
		Use:          "hushring",
		Short:        boldWhite("HushRing CLI for managing secrets"),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			ver, err := cmd.Flags().GetBool("version")
			if err != nil {
				return err
			}
			if ver {
				fmt.Println("v" + VERSION)
			}
			return nil
		},
	}
	root.Flags().BoolP("version", "v", false, "Shows HushRing version")

	initCmd := &cobra.Command{
		Use:   "init <project>",
		Short: "Initializes a project database",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			proj := strings.ToLower(args[0])
			vaultPath, err := config.VaultPath(cfg.VaultDir, proj)
			if err != nil {
				return err
			}
			if _, err := os.Stat(vaultPath); err == nil {
				v, err := vault.Open(cfg.VaultDir, proj)
				if err != nil {
					return err
				}
				v.Close()
				fmt.Printf("Project %q already exists at %s\n", proj, vaultPath)
				return nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}

			v, _, recKey, commit, _, err := createVault(cfg, proj, false)
			if err != nil {
				return err
			}
			defer v.Close()
			commit()

			boldGreenf("Initialized vault for %q at %s\n", proj, vaultPath)
			fmt.Println("Recovery key (shown once - save it offsite):")
			fmt.Println(recKey)
			return nil
		},
	}

	// called by the installer. (or the user if the user doesn't believe in installers)
	// only called once btw
	// optional btw. the gui still works without it.
	regGuiCmd := &cobra.Command{
		Use:          "register-gui",
		Short:        "Registers the hush:// protocol for the GUI (Optional). The GUI binary must be in PATH.",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if guipath, err := exec.LookPath("hushring-gui"); err == nil {
				if err := protocol.Register(guipath); err != nil {
					return fmt.Errorf("couldn't register hush:// handler: %w", err)
				}
				boldGreenf("hush:// handler registered successfully\n")
				return nil
			} else {
				return errors.New("cannot find hushring-gui on path")
			}
		},
	}

	listCmd := &cobra.Command{
		Use:          "list [project] [env]",
		Short:        "Lists projects. Lists keys for the project. Lists keys in the env if specified.",
		Args:         cobra.MaximumNArgs(2),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				projs, err := vault.ListProjects(cfg.VaultDir)
				if err != nil {
					return err
				}
				if len(projs) == 0 {
					return errors.New("no projects to list")
				}
				fmt.Println("Projects list: ")
				fmt.Println("---------------")
				for _, p := range projs {
					fmt.Println(p)
				}
				return nil
			}
			v, err := vault.Open(cfg.VaultDir, args[0])
			if err != nil {
				return err
			}
			defer v.Close()
			envs := []string{}
			if len(args) == 2 && args[1] != "" {
				if err := config.ValidateName(args[1]); err != nil {
					return err
				}
				envs = []string{args[1]}
			} else {
				envs, err = v.ListEnvs()
				if err != nil {
					return err
				}
			}
			for _, e := range envs {
				keys, err := v.ListKeys(e)
				if err != nil {
					return err
				}
				if len(keys) == 0 {
					return errors.New("no keys to show")
				}
				printKeyTable(fmt.Sprintf("Keys for %s/%s:", args[0], e), keys)
			}
			return nil
		},
	}

	importCmd := &cobra.Command{
		Use:          "import-env <project> <env> <.env filepath>",
		Short:        "Imports .env file into specified project's specified environment",
		SilenceUsage: true,
		Args:         cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateName(args[0]); err != nil {
				return errors.New("invalid project name")
			}
			if err := config.ValidateName(args[1]); err != nil {
				return errors.New("invalid env name")
			}
			scn := bufio.NewScanner(os.Stdin)
			entries, err := envfile.ParseFile(args[2])
			if err != nil {
				return err
			}
			if err := envfile.CheckNoRefs(entries); err != nil {
				return err
			}
			boldRedf("This will overwrite any existing keys for %s/%s (if any. Safe to run first time). Continue? [y/N]: ", args[0], args[1])
			if !scn.Scan() {
				return errors.New("aborted")
			}
			input := strings.ToLower(strings.TrimSpace(scn.Text()))
			switch input {
			case "", "n", "no":
				return errors.New("aborted")
			case "y", "yes":
				v, dek, err := unlockVault(cfg, args[0])
				if err != nil {
					return err
				}
				defer v.Close()
				defer crypto.Zero(dek)
				err = v.WithTx(func(tx *sql.Tx) error {
					for _, e := range entries {
						if err := vault.SetTx(tx, dek, args[1], e.Name, []byte(e.Raw)); err != nil {
							return err
						}
					}
					return nil
				})
				if err != nil {
					return err
				}
				boldGreenf("Imported %d keys into %s/%s\n", len(entries), args[0], args[1])
				return nil
			default:
				return errors.New("invalid option")
			}
		},
	}

	applyCmd := &cobra.Command{
		Use:          "apply <project> <env> <.hrapply file path>",
		Short:        "Executes .hrapply file directives on given project. Pass '-' as file path to take input from stdin directly",
		SilenceUsage: true,
		Args:         cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateName(args[0]); err != nil {
				return err
			}
			if err := config.ValidateName(args[1]); err != nil {
				return err
			}
			var (
				dirs []apply.Directive
				err  error
			)
			if args[2] == "-" {
				dirs, err = apply.ParseReader(os.Stdin)
			} else {
				dirs, err = apply.ParseFile(args[2])
			}
			if err != nil {
				return err
			}
			v, dek, err := unlockVault(cfg, args[0])
			if err != nil {
				return err
			}
			defer v.Close()
			defer crypto.Zero(dek)
			res, err := apply.Execute(v, dek, args[1], dirs)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "Action\tCount")
			fmt.Fprintln(w, "------\t-----")
			fmt.Fprintf(w, "Added\t%d\n", res.Added)
			fmt.Fprintf(w, "Updated\t%d\n", res.Updated)
			fmt.Fprintf(w, "Upserted\t%d\n", res.Set)
			fmt.Fprintf(w, "Deleted\t%d\n", res.Deleted)
			w.Flush()
			fmt.Println()
			del, err := cmd.Flags().GetBool("delete")
			if err != nil {
				return err
			}
			if args[2] != "-" {
				if del {
					if err := os.Remove(args[2]); err != nil {
						return fmt.Errorf("applied changes, but failed to delete %q: %w", args[2], err)
					}
					fmt.Printf("Deleted %s\n", args[2])
				} else {
					fmt.Fprintf(os.Stderr, "--delete flag not passed so file not deleted. Delete %s if done\n", args[2])
				}
			}
			return nil
		},
	}

	applyCmd.Flags().BoolP("delete", "d", false, "Deletes .hrapply file after success")

	crudCmds := func(name, verb string, fn func(*vault.Vault, []byte, string, string, []byte) error) *cobra.Command {
		c := &cobra.Command{
			Use:          name + " <project> <env> <key>",
			Short:        (strings.ToUpper(name[:1]) + name[1:]) + " a secret in the project's env. Takes input from stdin",
			Args:         cobra.ExactArgs(3),
			SilenceUsage: true,
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := config.ValidateName(args[0]); err != nil {
					return fmt.Errorf("invalid project name: %w", err)
				}
				if err := config.ValidateName(args[1]); err != nil {
					return fmt.Errorf("invalid env name: %w", err)
				}
				if err := config.ValidateName(args[2]); err != nil {
					return fmt.Errorf("invalid key name: %w", err)
				}
				v, dek, err := unlockVault(cfg, args[0])
				if err != nil {
					return err
				}
				defer v.Close()
				defer crypto.Zero(dek)
				secret, err := readSec(cmd)
				if err != nil {
					return err
				}
				defer crypto.Zero(secret)
				if len(secret) == 0 {
					return errors.New("empty secret not allowed")
				}
				if err := fn(v, dek, args[1], args[2], secret); err != nil {
					return err
				}
				fmt.Fprintf(color.Output, "%s %s in %s/%s\n", verb, args[2], args[0], args[1])
				return nil
			},
		}
		c.Flags().Bool("stdin", false, "Read secret from stdin")
		return c
	}

	addCmd := crudCmds("add", boldGreen("Added"), (*vault.Vault).Add)
	updateCmd := crudCmds("update", boldGreen("Updated"), (*vault.Vault).Update)
	setCmd := crudCmds("set", boldGreen("Set"), (*vault.Vault).Set)

	deleteCmd := &cobra.Command{
		Use:          "delete <project> <env> <key>",
		Short:        "Delete a key in the project's env",
		Args:         cobra.ExactArgs(3),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateName(args[0]); err != nil {
				return fmt.Errorf("invalid project name: %w", err)
			}
			if err := config.ValidateName(args[1]); err != nil {
				return fmt.Errorf("invalid env name: %w", err)
			}
			if err := config.ValidateName(args[2]); err != nil {
				return fmt.Errorf("invalid key name: %w", err)
			}
			v, dek, err := unlockVault(cfg, args[0])
			if err != nil {
				return err
			}
			defer v.Close()
			defer crypto.Zero(dek)
			if err := v.Delete(args[1], args[2]); err != nil {
				return err
			}
			boldRedf("Deleted %s in %s/%s\n", args[2], args[0], args[1])
			return nil
		},
	}

	runCmd := &cobra.Command{
		Use:          "run --env <envfile> [--target <env>] -- <cmd> [args...]",
		Short:        "Runs given command with envs decrypted and injected into process memory",
		SilenceUsage: true,
		Args:         cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			envpath, err := cmd.Flags().GetString("env")
			if err != nil {
				return err
			}
			target, err := cmd.Flags().GetString("target")
			if err != nil {
				return err
			}
			if target != "" {
				if err := config.ValidateName(target); err != nil {
					return fmt.Errorf("invalid target env: %w", err)
				}
			}
			entries, err := envfile.ParseFile(envpath)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("file %s does not exist", envpath)
				}
				return err
			}
			type ov struct {
				v   *vault.Vault
				dek []byte
			}
			vaults := make(map[string]ov)
			clearingFunc := func() {
				for _, kv := range vaults {
					crypto.Zero(kv.dek)
					kv.v.Close()
				}
				clear(vaults)
			}
			defer clearingFunc()
			envmap := make(map[string]string)
			for _, kv := range os.Environ() {
				if k, v, ok := strings.Cut(kv, "="); ok {
					envmap[k] = v
				}
			}
			warnDef := false
			usedTarget := false
			for _, e := range entries {
				if !e.IsRef {
					envmap[e.Name] = e.Raw
					continue
				}
				kv, ok := vaults[e.Ref.Project]
				if !ok {
					v, dek, err := unlockVault(cfg, e.Ref.Project)
					if err != nil {
						if cfg.FailClosed {
							if errors.Is(err, os.ErrNotExist) {
								return fmt.Errorf("project %s does not exist", e.Ref.Project)
							}
							return err
						}
						fmt.Fprintf(os.Stderr, "warning: could not unlock %s: %v\n", e.Ref.Project, err)
						continue
					}
					kv = ov{v: v, dek: dek}
					vaults[e.Ref.Project] = kv
				}
				envName := e.Ref.Env
				if envName == protocol.EnvPlaceholder {
					if target != "" {
						envName = target
						usedTarget = true
					} else {
						envName = cfg.DefaultEnv
						if !warnDef {
							fmt.Fprintf(os.Stderr, "using default env %q for @env\n", envName)
							warnDef = true
						}
					}
				}
				val, err := kv.v.Get(kv.dek, envName, e.Ref.Key)
				if err != nil {
					if cfg.FailClosed {
						return fmt.Errorf("%s/%s/%s: %w", e.Ref.Project, envName, e.Ref.Key, err)
					}
					fmt.Fprintf(os.Stderr, "warning: %s/%s/%s: %v\n", e.Ref.Project, envName, e.Ref.Key, err)
					continue
				}
				envmap[e.Name] = string(val)
				crypto.Zero(val)
			}
			if target != "" && !usedTarget {
				fmt.Printf("warning: --target %q passed, but no entry uses @env (no effect)\n", target)
			}
			clearingFunc()
			envs := make([]string, 0, len(envmap))
			for k, v := range envmap {
				envs = append(envs, k+"="+v)
			}
			child := exec.Command(args[0], args[1:]...)
			child.Stdin = os.Stdin
			child.Stdout = os.Stdout
			child.Stderr = os.Stderr
			child.Env = envs
			if err := child.Run(); err != nil {
				// ooooo... new discovery
				if exErr, ok := errors.AsType[*exec.ExitError](err); ok {
					os.Exit(exErr.ExitCode())
				}
				return err
			}
			return nil
		},
	}

	runCmd.Flags().String("env", ".env", "Path to .env file")
	runCmd.Flags().StringP("target", "t", "", "Vault env to substitute for @env")
	runCmd.Flags().SetInterspersed(false)

	deleteProjCmd := &cobra.Command{
		Use:          "delete-project <project>",
		Short:        "Deletes a project's vault",
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateName(args[0]); err != nil {
				return err
			}
			v, err := config.VaultPath(cfg.VaultDir, args[0])
			if err != nil {
				return err
			}
			f, err := os.Stat(v)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("project %s does not exist", args[0])
				}
				return err
			}
			if f.IsDir() {
				return errors.New("provided project path is a directory")
			}
			scn := bufio.NewScanner(os.Stdin)
			boldRedf("This command will delete all envs and keys of %s. Continue? (y/N): ", args[0])
			if !scn.Scan() {
				return errors.New("aborted")
			}
			input := strings.ToLower(strings.TrimSpace(scn.Text()))
			switch input {
			case "", "n", "no":
				return errors.New("aborted")
			case "y", "yes":
				v, err := config.VaultPath(cfg.VaultDir, args[0])
				if err != nil {
					return err
				}
				if err := os.Remove(v); err != nil {
					return fmt.Errorf("cannot remove project %s: %w", args[0], err)
				}
				boldRedf("Project %s removed\n", args[0])
				return nil
			default:
				return errors.New("invalid option")
			}
		},
	}

	deleteEnvCmd := &cobra.Command{
		Use:          "delete-env <project> <env>",
		Short:        "Deletes all the keys of the env of the project",
		SilenceUsage: true,
		Args:         cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateName(args[0]); err != nil {
				return err
			}
			if err := config.ValidateName(args[1]); err != nil {
				return err
			}
			v, err := vault.Open(cfg.VaultDir, args[0])
			if err != nil {
				return err
			}
			defer v.Close()
			envs, err := v.ListEnvs()
			if err != nil {
				return err
			}
			if !slices.Contains(envs, args[1]) {
				return fmt.Errorf("env %s of project %s not found", args[1], args[0])
			}
			scn := bufio.NewScanner(os.Stdin)
			boldRedf("This command will delete all keys of %s. Continue? (y/N): ", args[1])
			if !scn.Scan() {
				return errors.New("aborted")
			}
			input := strings.ToLower(strings.TrimSpace(scn.Text()))
			switch input {
			case "", "n", "no":
				return errors.New("aborted")
			case "y", "yes":
				keys, err := v.ListKeys(args[1])
				if err != nil {
					return err
				}
				err = v.WithTx(func(tx *sql.Tx) error {
					for _, k := range keys {
						if err := vault.DeleteTx(tx, args[1], k.Key); err != nil {
							return err
						}
					}
					return nil
				})
				if err != nil {
					return fmt.Errorf("couldn't delete env: %w", err)
				}
				boldRedf("Deleted env %s (%d keys) from %s\n", args[1], len(keys), args[0])
				return nil
			default:
				return errors.New("invalid option")
			}
		},
	}

	exportBakCmd := &cobra.Command{
		Use:          "export <project> [export_path]",
		Short:        "Exports the project vault",
		SilenceUsage: true,
		Args:         cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			proj := strings.ToLower(args[0])
			if err := config.ValidateName(proj); err != nil {
				return err
			}
			exp := "."
			if len(args) == 2 && args[1] != "" {
				exp = args[1]
			}
			path, err := config.VaultPath(cfg.VaultDir, proj)
			if err != nil {
				return err
			}
			dir, err := os.Stat(exp)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("cannot find export directory %s", exp)
				}
				return err
			}
			if !dir.IsDir() {
				return errors.New("export path is not a directory")
			}
			src, err := os.Open(path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("project %s does not exist", proj)
				}
				return err
			}
			defer src.Close()
			force, err := cmd.Flags().GetBool("force")
			if err != nil {
				return err
			}
			srcf, err := src.Stat()
			if err != nil {
				return err
			}
			dp := filepath.Join(exp, proj+".bak")
			if dst, err := os.Stat(dp); err == nil {
				if !dst.Mode().IsRegular() {
					return fmt.Errorf("backup path %s is not a regular file", dp)
				}
				if !force {
					if srcf.Size() == dst.Size() {
						sHash, err := readerSHA256(src)
						if err != nil {
							return err
						}
						dHash, err := fileSHA256(dp)
						if err != nil {
							return err
						}
						if sHash == dHash {
							fmt.Printf("Backup at %s is already up to date\n", dp)
							return nil
						}
					}
					return fmt.Errorf("backup already exists at %s and mismatches current vault (use --force to overwrite)", dp)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			tmp, err := os.CreateTemp(exp, proj+".bak.*.tmp")
			if err != nil {
				return fmt.Errorf("could not create temp file: %w", err)
			}
			tmppath := tmp.Name()
			ok, closed := false, false
			defer func() {
				if !closed {
					tmp.Close()
				}
				if !ok {
					os.Remove(tmppath)
				}
			}()
			if _, err := io.Copy(tmp, src); err != nil {
				return fmt.Errorf("could not create backup: %w", err)
			}
			if err := tmp.Sync(); err != nil {
				return fmt.Errorf("could not sync backup: %w", err)
			}
			err = tmp.Close()
			closed = true
			if err != nil {
				return err
			}
			if err := os.Rename(tmppath, dp); err != nil {
				return fmt.Errorf("could not save backup: %w", err)
			}
			ok = true
			boldGreenf("Exported backup for %s to %s\n", proj, dp)
			return nil
		},
	}
	exportBakCmd.Flags().BoolP("force", "f", false, "Overwrite an existing backup")

	importBakCmd := &cobra.Command{
		Use:          "import <backup_file>",
		Short:        "Imports the backup as a vault. Requires recovery key",
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			bak := args[0]
			info, err := os.Stat(bak)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("cannot find %s", bak)
				}
				return err
			}
			if info.IsDir() {
				return errors.New("backup path is a directory")
			}
			proj, ok := strings.CutSuffix(strings.ToLower(filepath.Base(bak)), ".bak")
			if !ok {
				return errors.New("backup file must end in .bak")
			}
			if err := config.ValidateName(proj); err != nil {
				return fmt.Errorf("invalid project name %q: %w", proj, err)
			}
			force, err := cmd.Flags().GetBool("force")
			if err != nil {
				return err
			}
			projects, err := vault.ListProjects(cfg.VaultDir)
			if err != nil {
				return fmt.Errorf("cannot list existing projects: %w", err)
			}
			exists := slices.Contains(projects, proj)
			if exists && !force {
				return fmt.Errorf("project %s already exists (use --force to overwrite)", proj)
			}
			v, err := vault.OpenPath(bak)
			if err != nil {
				return err
			}
			defer v.Close()
			envs, err := v.ListEnvs()
			if err != nil {
				return err
			}
			keysByEnv := make(map[string][]vault.SecretEntry, len(envs))
			for _, e := range envs {
				keys, err := v.ListKeys(e)
				if err != nil {
					return err
				}
				if len(keys) == 0 {
					continue
				}
				keysByEnv[e] = keys
				printKeyTable(fmt.Sprintf("Keys for %s/%s:", bak, e), keys)
			}
			scn := bufio.NewScanner(os.Stdin)
			if exists {
				boldRedf("Project %q already exists; matching keys will be overwritten. Continue? (y/N): ", proj)
			} else {
				fmt.Print("This will create a new vault with new recovery key. Continue? (y/N): ")
			}
			if !scn.Scan() {
				return errors.New("aborted")
			}
			switch strings.ToLower(strings.TrimSpace(scn.Text())) {
			case "", "n", "no":
				return errors.New("aborted")
			case "y", "yes":
			// this block without return goes to execute next code after switch
			// can you believe it?
			default:
				return errors.New("invalid choice")
			}
			recv, err := unlock.PromptPass("Enter recovery key for backup: ")
			if err != nil {
				return err
			}
			defer crypto.Zero(recv)
			count, newrec, err := importBackup(cfg, v, proj, exists, envs, keysByEnv, recv)
			if err != nil {
				return err
			}
			boldGreenf("Imported %d keys into %q\n", count, proj)
			if !exists {
				fmt.Println("New recovery key (shown once - save it offsite):")
				fmt.Println(newrec)
			}
			return nil
		},
	}
	importBakCmd.Flags().BoolP("force", "f", false, "Imports and overwrites the project envs and keys on conflict")

	root.AddGroup(&cobra.Group{
		ID:    "secrets",
		Title: boldWhite("Secret Management Commands: "),
	}, &cobra.Group{
		ID:    "prj-mng",
		Title: boldWhite("Project Management Commands: "),
	}, &cobra.Group{
		ID:    "workflow",
		Title: boldWhite("Workflow Commands: "),
	})
	addCmd.GroupID = "secrets"
	updateCmd.GroupID = "secrets"
	setCmd.GroupID = "secrets"
	deleteCmd.GroupID = "secrets"
	initCmd.GroupID = "prj-mng"
	deleteProjCmd.GroupID = "prj-mng"
	deleteEnvCmd.GroupID = "prj-mng"
	exportBakCmd.GroupID = "prj-mng"
	importBakCmd.GroupID = "prj-mng"
	importCmd.GroupID = "workflow"
	applyCmd.GroupID = "workflow"
	runCmd.GroupID = "workflow"

	cobra.AddTemplateFunc("cleanFlags", func(s string) string {
		return strings.ReplaceAll(s, "[=true|false]", "")
	})

	tmpl := strings.ReplaceAll(
		root.UsageTemplate(),
		".FlagUsages | trimTrailingWhitespaces",
		".FlagUsages | trimTrailingWhitespaces | cleanFlags",
	)
	tmpl = strings.Replace(tmpl, "Usage:", boldWhite("Usage:"), 1)
	tmpl = strings.Replace(tmpl, "Additional Commands:", boldWhite("Additional Commands:"), 1)
	tmpl = strings.Replace(tmpl, "Flags:", boldWhite("Flags:"), 1)
	tmpl = strings.ReplaceAll(
		tmpl,
		"{{rpad .Name .NamePadding }}",
		boldGreen("{{rpad .Name .NamePadding }}"),
	)
	tmpl = strings.ReplaceAll(
		tmpl,
		"{{.Short}}",
		italic("{{.Short}}"),
	)
	root.SetUsageTemplate(tmpl)
	root.AddCommand(initCmd, regGuiCmd, listCmd, importCmd, applyCmd, addCmd, updateCmd, setCmd, deleteCmd, runCmd, deleteProjCmd, deleteEnvCmd, exportBakCmd, importBakCmd)
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
