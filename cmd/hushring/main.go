package main

import (
	"bufio"
	"bytes"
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
			proj := args[0]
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
					return xerr
				}
				if cfg.UnlockMode == config.UnlockModeEnv {
					envName := cfg.MasterKeyEnv
					if envName == "" {
						envName = "HUSHRING_MASTER_KEY"
					}
					return fmt.Errorf("unlock_mode is %q but %s is not set; set it before running init", cfg.UnlockMode, envName)
				}
				raw, err := crypto.GenerateDEK()
				if err != nil {
					return err
				}
				defer crypto.Zero(raw)
				daily = []byte(base64.StdEncoding.EncodeToString(raw))
				genDaily = true
			} else if xerr != nil {
				return xerr
			}
			defer crypto.Zero(daily)

			var (
				note         string
				savedKeyring bool
				savedKeyfile string
				cleanupDaily = true
			)
			defer func() {
				if !cleanupDaily {
					return
				}
				if savedKeyring {
					_ = unlock.Delete(unlock.DefKeyring)
				}
				if savedKeyfile != "" {
					_ = os.Remove(savedKeyfile)
				}
			}()

			if genDaily {
				useKeyfile := cfg.UnlockMode == config.UnlockModeKeyfile
				if cfg.UnlockMode == config.UnlockModeKeyring || cfg.UnlockMode == config.UnlockModeAuto {
					if unlock.Available() {
						if err := unlock.Set(unlock.DefKeyring, daily); err == nil {
							savedKeyring = true
							note = "Daily key saved to OS keyring."
						} else if cfg.UnlockMode == config.UnlockModeKeyring {
							return fmt.Errorf("save daily key to OS keyring: %w", err)
						}
					} else if cfg.UnlockMode == config.UnlockModeKeyring {
						return errors.New("unlock_mode is keyring, but OS keyring is unavailable")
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
							return err
						}
					}
					if err := os.MkdirAll(filepath.Dir(kf), 0o700); err != nil {
						return err
					}
					f, err := os.OpenFile(kf, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o400)
					if err != nil {
						return fmt.Errorf("create keyfile %s: %w", kf, err)
					}
					_, err = f.Write(daily)
					if err != nil {
						f.Close()
						os.Remove(kf)
						return err
					}
					err = f.Close()
					if err != nil {
						os.Remove(kf)
						return err
					}
					savedKeyfile = kf
					cfg.KeyfilePath = kf
					note = fmt.Sprintf("Daily key saved to %s (0400).", kf)
				}
			}

			recKey, err := crypto.GenerateRecoveryKey()
			if err != nil {
				return err
			}
			recb := []byte(recKey)
			defer crypto.Zero(recb)

			v, created, err := vault.Init(cfg.VaultDir, proj, daily, recb)
			if err != nil {
				return err
			}
			defer v.Close()

			if !created {
				fmt.Printf("Project %q already exists at %s\n", proj, vaultPath)
				return nil
			}
			cleanupDaily = false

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

			boldGreenf("Initialized vault for %q at %s\n", proj, vaultPath)
			if note != "" {
				fmt.Println(note)
			}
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
				v := cfg.VaultDir
				dir, err := os.ReadDir(v)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						return errors.New("no projects to list")
					}
					return err
				}
				if len(dir) == 0 {
					return errors.New("no projects to list")
				}
				fmt.Println("Projects list: ")
				fmt.Println("---------------")
				for _, d := range dir {
					if d.IsDir() {
						continue
					}
					p, ok := strings.CutSuffix(d.Name(), ".db")
					if !ok {
						continue
					}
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
				fmt.Printf("Keys for %s/%s:\n", args[0], e)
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
			return nil
		},
	}

	importCmd := &cobra.Command{
		Use:          "import <project> <env> <.env filepath>",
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
	root.AddCommand(initCmd, regGuiCmd, listCmd, importCmd, applyCmd, addCmd, updateCmd, setCmd, deleteCmd, runCmd, deleteProjCmd, deleteEnvCmd)
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
