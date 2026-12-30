package tui

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ServerDeveloper9447/hushring/internal/apply"
	"github.com/ServerDeveloper9447/hushring/internal/config"
	"github.com/ServerDeveloper9447/hushring/internal/crypto"
	"github.com/ServerDeveloper9447/hushring/internal/envfile"
	"github.com/ServerDeveloper9447/hushring/internal/protocol"
	"github.com/ServerDeveloper9447/hushring/internal/unlock"
	"github.com/ServerDeveloper9447/hushring/internal/vault"

	"github.com/charmbracelet/bubbles/filepicker"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type screen int

const (
	screenProjects screen = iota
	screenVault
	screenForm
	screenConfirm
	screenRecovery
	screenFileTree
	screenApplyEditor
)

type formKind int

const (
	formUnlockPass formKind = iota
	formNewProject
	formNewProjectPass
	formAddKey
	formUpdateKey
	formSetKey
	formExportBak
	formImportBak
	formImportBakPass
	formImportEnv
	formApplyFile
)

type pendingImport struct {
	proj   string
	bv     *vault.Vault
	envs   []string
	recv   []byte
	exists bool
}

type model struct {
	cfg config.Config

	screen     screen
	prevScreen screen
	width      int
	height     int

	projects []string
	projIdx  int

	// DEK is zeroed on lock and exit.
	proj   string
	v      *vault.Vault
	dek    []byte
	envs   []string
	envIdx int
	keys   []vault.SecretEntry
	keyIdx int

	fp         filepicker.Model
	fpReady    bool
	fpPathIdx  int
	editor     textarea.Model
	editorEnv  string
	editorInit bool

	// Pending target from `open <hush:// url>` or config.LastEnv.
	wantEnv string
	wantKey string

	form         formKind
	formTitle    string
	formNote     string
	inputs       []textinput.Model
	labels       []string
	secretFields []bool
	focusIdx     int
	formData     string

	confirmTitle  string
	confirmBody   string
	confirmYes    func() error
	confirmCancel func()
	stagedBak     *vault.StagedBackup
	pendingImport *pendingImport

	recTitle string
	recKey   string

	status    string
	statusErr bool
}

// Run launches the HushRing TUI. If target is non-nil it overrides
// config.LastProject and config.LastEnv.
func Run(cfg config.Config, target *protocol.Target) error {
	m := newModel(cfg, target)
	defer m.lockVault()

	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func newModel(cfg config.Config, target *protocol.Target) *model {
	m := &model{
		cfg:    cfg,
		screen: screenProjects,
	}
	m.reloadProjects()

	startProj := ""
	if target != nil && target.Project != "" {
		startProj = strings.ToLower(target.Project)
		m.wantEnv = target.Env
		m.wantKey = target.Key
	} else if cfg.LastProject != "" {
		startProj = strings.ToLower(cfg.LastProject)
		m.wantEnv = cfg.LastEnv
	}

	if startProj != "" {
		if slices.Contains(m.projects, startProj) {
			m.beginOpenProject(startProj)
		} else {
			m.setErr(fmt.Sprintf("project %q not found", startProj))
		}
	}
	return m
}

func (m *model) Init() tea.Cmd {
	if m.screen == screenForm {
		return textinput.Blink
	}
	return nil
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if m.fpReady {
			m.fp.SetHeight(max(6, m.height-8))
		}
		if m.editorInit {
			m.editor.SetWidth(max(40, m.width-8))
			m.editor.SetHeight(max(6, m.height-12))
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.lockVault()
			return m, tea.Quit
		}
		switch m.screen {
		case screenProjects:
			return m.updateProjects(msg)
		case screenVault:
			return m.updateVault(msg)
		case screenForm:
			return m.updateForm(msg)
		case screenConfirm:
			return m.updateConfirm(msg)
		case screenRecovery:
			return m.updateRecovery(msg)
		case screenFileTree:
			return m.updateFileTree(msg)
		case screenApplyEditor:
			return m.updateApplyEditor(msg)
		}
	}
	switch m.screen {
	case screenForm:
		if m.focusIdx < len(m.inputs) {
			var cmd tea.Cmd
			m.inputs[m.focusIdx], cmd = m.inputs[m.focusIdx].Update(msg)
			return m, cmd
		}
	case screenFileTree:
		if m.fpReady {
			var cmd tea.Cmd
			m.fp, cmd = m.fp.Update(msg)
			return m, cmd
		}
	case screenApplyEditor:
		if m.editorInit {
			var cmd tea.Cmd
			m.editor, cmd = m.editor.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m *model) updateProjects(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		m.lockVault()
		return m, tea.Quit
	case "up", "k":
		if m.projIdx > 0 {
			m.projIdx--
		}
	case "down", "j":
		if m.projIdx < len(m.projects)-1 {
			m.projIdx++
		}
	case "enter":
		if len(m.projects) > 0 {
			m.wantEnv = ""
			m.wantKey = ""
			m.beginOpenProject(m.projects[m.projIdx])
		}
	case "n":
		m.openForm(formNewProject, "New Project", "Creates vaults/<project>.db (lowercased).", []fieldSpec{
			{label: "Project name", placeholder: "e.g. my-app"},
		}, "")
		return m, textinput.Blink
	case "d":
		if len(m.projects) == 0 {
			return m, nil
		}
		proj := m.projects[m.projIdx]
		m.openConfirm(
			"Delete Project",
			fmt.Sprintf("Delete all envs and keys in %q? (y/N)", proj),
			func() error {
				p, err := config.VaultPath(m.cfg.VaultDir, proj)
				if err != nil {
					return err
				}
				if err := os.Remove(p); err != nil {
					return err
				}
				if m.cfg.LastProject == proj {
					m.cfg.LastProject = ""
					m.cfg.LastEnv = ""
					_ = config.Save(m.cfg)
				}
				m.reloadProjects()
				m.setStatus(fmt.Sprintf("Deleted project %q", proj))
				return nil
			},
		)
	case "i":
		m.openForm(formImportBak, "Import Backup (.bak)", "Restores a .bak file using its recovery key.", []fieldSpec{
			{label: "Backup path (.bak)", placeholder: "/path/to/project.bak"},
			{label: "Recovery key", placeholder: "backup recovery key", secret: true},
		}, "")
		return m, textinput.Blink
	case "r":
		m.reloadProjects()
		m.setStatus("Refreshed project list")
	}
	return m, nil
}

func (m *model) updateVault(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		m.lockVault()
		return m, tea.Quit
	case "l", "esc", "b":
		m.lockVault()
		m.reloadProjects()
		m.screen = screenProjects
		m.setStatus("Vault locked")
	case "tab", "right", "shift+tab", "left":
		if len(m.envs) == 0 {
			return m, nil
		}
		step := 1
		if msg.String() == "shift+tab" || msg.String() == "left" {
			step = -1
		}
		m.envIdx = (m.envIdx + step + len(m.envs)) % len(m.envs)
		m.reloadKeys()
		m.saveLast()
	case "up", "k":
		if m.keyIdx > 0 {
			m.keyIdx--
		}
	case "down", "j":
		if m.keyIdx < len(m.keys)-1 {
			m.keyIdx++
		}
	case "a":
		env := m.currentEnv()
		m.openForm(formAddKey, "Add Key", formEnvNote(m.proj, env), []fieldSpec{
			{label: "Environment", initial: env, placeholder: "e.g. dev"},
			{label: "Key name", placeholder: "e.g. API_KEY"},
			{label: "Secret value", placeholder: "write-only", secret: true},
		}, "")
		return m, textinput.Blink
	case "s":
		env := m.currentEnv()
		key := ""
		if k, ok := m.currentKey(); ok {
			key = k.Key
		}
		m.openForm(formSetKey, "Set Key (upsert)", formEnvNote(m.proj, env), []fieldSpec{
			{label: "Environment", initial: env, placeholder: "e.g. dev"},
			{label: "Key name", initial: key, placeholder: "e.g. FEATURE_FLAG"},
			{label: "Secret value", placeholder: "write-only", secret: true},
		}, "")
		return m, textinput.Blink
	case "u":
		k, ok := m.currentKey()
		if !ok {
			m.setErr("No key selected")
			return m, nil
		}
		env := m.currentEnv()
		m.openForm(formUpdateKey, "Update Key", fmt.Sprintf("Updating %s/%s/%s (existing value is hidden).", m.proj, env, k.Key), []fieldSpec{
			{label: "New secret value", placeholder: "write-only", secret: true},
		}, k.Key)
		return m, textinput.Blink
	case "d":
		k, ok := m.currentKey()
		if !ok {
			m.setErr("No key selected")
			return m, nil
		}
		env := m.currentEnv()
		m.openConfirm(
			"Delete Key",
			fmt.Sprintf("Delete %s from %s/%s? (y/N)", k.Key, m.proj, env),
			func() error {
				if err := m.v.Delete(env, k.Key); err != nil {
					return err
				}
				m.reloadEnvs(env)
				m.saveLast()
				m.setStatus(fmt.Sprintf("Deleted %s from %s/%s", k.Key, m.proj, env))
				return nil
			},
		)
	case "D":
		env := m.currentEnv()
		if env == "" {
			m.setErr("No environment selected")
			return m, nil
		}
		m.openConfirm(
			"Delete Environment",
			fmt.Sprintf("Delete all keys in %s/%s? (y/N)", m.proj, env),
			func() error {
				k, err := m.v.DeleteEnv(env)
				if err != nil {
					return err
				}
				m.reloadEnvs("")
				m.saveLast()
				m.setStatus(fmt.Sprintf("Deleted env %s (%d keys)", env, k))
				return nil
			},
		)
	case "p":
		env := m.currentEnv()
		m.openForm(formApplyFile, "Apply .hrapply File", "Enter a path or press ctrl+o to browse files (single file only).", []fieldSpec{
			{label: "Environment", initial: env, placeholder: "e.g. dev"},
			{label: ".hrapply file path", placeholder: "/path/to/changes.hrapply"},
		}, "")
		return m, textinput.Blink
	case "P":
		env := m.currentEnv()
		if env == "" {
			m.setErr("No environment selected; press a to add a key first")
			return m, nil
		}
		return m, m.openApplyEditor(env)
	case "i":
		env := m.currentEnv()
		m.openForm(formImportEnv, "Import .env File", "Enter a path or press ctrl+o to browse files. Refuses unescaped hush:// refs.", []fieldSpec{
			{label: "Environment", initial: env, placeholder: "e.g. dev"},
			{label: ".env file path", placeholder: "/path/to/.env"},
		}, "")
		return m, textinput.Blink
	case "e":
		m.openForm(formExportBak, "Export Backup (.bak)", fmt.Sprintf("Exports %s.bak using SQLite VACUUM INTO.", m.proj), []fieldSpec{
			{label: "Export directory", initial: ".", placeholder: "."},
		}, "")
		return m, textinput.Blink
	case "r":
		m.reloadEnvs(m.currentEnv())
		m.setStatus("Refreshed vault")
	}
	return m, nil
}

func (m *model) updateForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.form == formImportBakPass {
			m.cleanupPendingImport()
		}
		m.clearInputs()
		m.screen = m.prevScreen
		return m, nil
	case "tab", "down", "shift+tab", "up":
		if len(m.inputs) <= 1 {
			return m, nil
		}
		step := 1
		if msg.String() == "shift+tab" || msg.String() == "up" {
			step = -1
		}
		m.inputs[m.focusIdx].Blur()
		m.focusIdx = (m.focusIdx + step + len(m.inputs)) % len(m.inputs)
		return m, m.inputs[m.focusIdx].Focus()
	case "ctrl+o":
		if (m.form == formApplyFile || m.form == formImportEnv) && len(m.inputs) > 1 {
			return m, m.openFileTree(1)
		}
		return m, nil
	case "enter":
		if m.focusIdx < len(m.inputs)-1 {
			m.inputs[m.focusIdx].Blur()
			m.focusIdx++
			return m, m.inputs[m.focusIdx].Focus()
		}
		return m.submitForm()
	}
	if m.focusIdx < len(m.inputs) {
		var cmd tea.Cmd
		m.inputs[m.focusIdx], cmd = m.inputs[m.focusIdx].Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "y":
		fn := m.confirmYes
		m.confirmYes = nil
		m.confirmCancel = nil
		m.screen = m.prevScreen
		if fn != nil {
			if err := fn(); err != nil {
				m.setErr(err.Error())
			}
		}
	case "n", "esc", "enter":
		cancel := m.confirmCancel
		m.confirmYes = nil
		m.confirmCancel = nil
		m.screen = m.prevScreen
		if cancel != nil {
			cancel()
		}
		m.setStatus("Aborted")
	}
	return m, nil
}

func (m *model) updateRecovery(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter", "esc":
		m.recKey = ""
		if m.v != nil {
			m.screen = screenVault
		} else {
			m.reloadProjects()
			m.screen = screenProjects
		}
	}
	return m, nil
}

type fieldSpec struct {
	label       string
	placeholder string
	initial     string
	secret      bool
}

func (m *model) openForm(kind formKind, title, note string, fields []fieldSpec, data string) {
	m.prevScreen = m.screen
	m.screen = screenForm
	m.form = kind
	m.formTitle = title
	m.formNote = note
	m.formData = data
	m.focusIdx = 0
	m.labels = make([]string, len(fields))
	m.inputs = make([]textinput.Model, len(fields))
	m.secretFields = make([]bool, len(fields))
	for i, f := range fields {
		ti := textinput.New()
		ti.Prompt = ""
		ti.Placeholder = f.placeholder
		if f.initial != "" {
			ti.SetValue(f.initial)
		}
		if f.secret {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
		}
		ti.Width = 44
		if i == 0 {
			ti.Focus()
		}
		m.labels[i] = f.label
		m.inputs[i] = ti
		m.secretFields[i] = f.secret
	}
}

func (m *model) clearInputs() {
	for i := range m.inputs {
		m.inputs[i].Reset()
	}
	m.inputs = nil
	m.labels = nil
	m.secretFields = nil
	m.formData = ""
}

func (m *model) finishForm() {
	m.clearInputs()
	m.screen = m.prevScreen
}

func (m *model) keepFormErr(msg string) {
	for i := range m.inputs {
		if m.secretFields[i] {
			m.inputs[i].Reset()
		}
	}
	m.setErr(msg)
}

func (m *model) openConfirm(title, body string, onYes func() error) {
	m.prevScreen = m.screen
	m.screen = screenConfirm
	m.confirmTitle = title
	m.confirmBody = body
	m.confirmYes = onYes
	m.confirmCancel = nil
}

func (m *model) submitForm() (tea.Model, tea.Cmd) {
	vals := make([]string, len(m.inputs))
	for i := range m.inputs {
		vals[i] = m.inputs[i].Value()
	}
	kind := m.form
	data := m.formData

	switch kind {
	case formUnlockPass:
		pass := []byte(vals[0])
		defer crypto.Zero(pass)
		if err := m.unlockWithDaily(data, pass); err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		m.clearInputs()

	case formNewProject:
		proj := strings.ToLower(strings.TrimSpace(vals[0]))
		if err := config.ValidateName(proj); err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		if needsPassphrase(m.cfg) {
			m.finishForm()
			m.openForm(formNewProjectPass, "New Project Passphrase", fmt.Sprintf("Set daily passphrase for %q.", proj), []fieldSpec{
				{label: "Passphrase", placeholder: "daily passphrase", secret: true},
				{label: "Confirm passphrase", placeholder: "repeat passphrase", secret: true},
			}, proj)
			return m, textinput.Blink
		}
		res, err := vault.Create(m.cfg, proj, true)
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		m.finishForm()
		if res.SavedKeyfile != "" {
			m.cfg.KeyfilePath = res.SavedKeyfile
		}
		commitErr := res.Commit()
		m.setOpenVault(proj, res.Vault, res.DEK)
		if commitErr != nil {
			m.setErr(fmt.Sprintf("Created %q, warning: %v", proj, commitErr))
		}
		m.showRecovery("New Recovery Key (shown once)", res.Recovery)

	case formNewProjectPass:
		p1 := []byte(vals[0])
		p2 := []byte(vals[1])
		defer crypto.Zero(p1)
		defer crypto.Zero(p2)
		if len(p1) == 0 {
			m.keepFormErr("Passphrase cannot be empty")
			return m, nil
		}
		if string(p1) != string(p2) {
			m.keepFormErr("Passphrases do not match")
			return m, nil
		}
		v, dek, recKey, err := vault.InitWithPassphrase(m.cfg.VaultDir, data, p1)
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		m.finishForm()
		m.setOpenVault(data, v, dek)
		m.showRecovery("New Recovery Key (shown once)", recKey)

	case formAddKey, formSetKey:
		env := strings.TrimSpace(vals[0])
		keyName := strings.TrimSpace(vals[1])
		sec := []byte(vals[2])
		defer crypto.Zero(sec)
		if err := config.ValidateName(env); err != nil {
			m.keepFormErr("Invalid env: " + err.Error())
			return m, nil
		}
		if err := config.ValidateName(keyName); err != nil {
			m.keepFormErr("Invalid key: " + err.Error())
			return m, nil
		}
		if len(sec) == 0 {
			m.keepFormErr("Empty secret not allowed")
			return m, nil
		}
		var err error
		sec, err = envfile.CheckValue(sec)
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		if kind == formAddKey {
			err = m.v.Add(m.dek, env, keyName, sec)
		} else {
			err = m.v.Set(m.dek, env, keyName, sec)
		}
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		m.finishForm()
		m.reloadEnvs(env)
		m.saveLast()
		m.setStatus(fmt.Sprintf("Saved %s in %s/%s", keyName, m.proj, env))

	case formUpdateKey:
		env := m.currentEnv()
		sec := []byte(vals[0])
		defer crypto.Zero(sec)
		if len(sec) == 0 {
			m.keepFormErr("Empty secret not allowed")
			return m, nil
		}
		sec, err := envfile.CheckValue(sec)
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		if err := m.v.Update(m.dek, env, data, sec); err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		m.finishForm()
		m.reloadEnvs(env)
		m.setStatus(fmt.Sprintf("Updated %s in %s/%s", data, m.proj, env))

	case formApplyFile:
		env := strings.TrimSpace(vals[0])
		path := strings.TrimSpace(vals[1])
		if err := config.ValidateName(env); err != nil {
			m.keepFormErr("Invalid env: " + err.Error())
			return m, nil
		}
		dirs, err := apply.ParseFile(path)
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		res, err := apply.Execute(m.v, m.dek, env, dirs)
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		m.finishForm()
		m.reloadEnvs(env)
		m.saveLast()
		m.setStatus(fmt.Sprintf("Applied to %s: +%d ~%d =%d -%d", env, res.Added, res.Updated, res.Set, res.Deleted))

	case formImportEnv:
		env := strings.TrimSpace(vals[0])
		path := strings.TrimSpace(vals[1])
		if err := config.ValidateName(env); err != nil {
			m.keepFormErr("Invalid env: " + err.Error())
			return m, nil
		}
		entries, err := envfile.ParseFile(path)
		if err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		if err := envfile.CheckNoRefs(entries); err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		for _, e := range entries {
			if e.Raw == "" {
				m.keepFormErr(vault.ErrEmptySecret.Error())
				return m, nil
			}
		}
		m.finishForm()
		m.openConfirm(
			"Import .env",
			fmt.Sprintf("Import %d keys into %s/%s (overwrites matching keys)? (y/N)", len(entries), m.proj, env),
			func() error {
				err := m.v.WithTx(func(tx *sql.Tx) error {
					for _, e := range entries {
						if err := vault.SetTx(tx, m.dek, env, e.Name, []byte(e.Raw)); err != nil {
							return err
						}
					}
					return nil
				})
				if err != nil {
					return err
				}
				m.reloadEnvs(env)
				m.saveLast()
				m.setStatus(fmt.Sprintf("Imported %d keys into %s/%s", len(entries), m.proj, env))
				return nil
			},
		)

	case formExportBak:
		expDir := strings.TrimSpace(vals[0])
		if expDir == "" {
			expDir = "."
		}
		if err := m.runExport(expDir); err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}

	case formImportBak:
		bakPath := strings.TrimSpace(vals[0])
		recv := []byte(vals[1])
		if len(recv) == 0 {
			m.keepFormErr("Recovery key cannot be empty")
			return m, nil
		}
		if err := m.runImportBackup(bakPath, recv); err != nil {
			m.keepFormErr(err.Error())
			return m, nil
		}
		if m.form == formImportBakPass {
			return m, textinput.Blink
		}

	case formImportBakPass:
		pi := m.pendingImport
		if pi == nil {
			m.finishForm()
			m.setErr("No pending backup import")
			return m, nil
		}
		p1 := []byte(vals[0])
		defer crypto.Zero(p1)
		if len(p1) == 0 {
			m.keepFormErr("Passphrase cannot be empty")
			return m, nil
		}
		if !pi.exists {
			p2 := []byte(vals[1])
			defer crypto.Zero(p2)
			if string(p1) != string(p2) {
				m.keepFormErr("Passphrases do not match")
				return m, nil
			}
		}
		res, err := vault.ImportBackupWithPassphrase(m.cfg, pi.bv, pi.proj, pi.exists, pi.envs, pi.recv, p1)
		if err != nil {
			if errors.Is(err, vault.ErrInvalidRecoveryKey) {
				m.cleanupPendingImport()
				m.finishForm()
				m.setErr(err.Error())
				return m, nil
			}
			m.keepFormErr(err.Error())
			return m, nil
		}
		proj := pi.proj
		exists := pi.exists
		m.cleanupPendingImport()
		m.reloadProjects()
		m.finishForm()
		m.setStatus(fmt.Sprintf("Imported %d keys into %q", res.Count, proj))
		if !exists {
			m.showRecovery(fmt.Sprintf("Imported %d keys into %q — new recovery key", res.Count, proj), res.Recovery)
		}
	}
	return m, nil
}

func (m *model) beginOpenProject(proj string) {
	daily, err := unlock.ResolveNonInteractiveKey(m.cfg)
	if errors.Is(err, unlock.ErrNoKeySource) {
		m.openForm(formUnlockPass, "Unlock Project", fmt.Sprintf("Enter passphrase for %q.", proj), []fieldSpec{
			{label: "Passphrase", placeholder: "daily passphrase", secret: true},
		}, proj)
		return
	}
	if err != nil {
		m.setErr(err.Error())
		m.screen = screenProjects
		return
	}
	defer crypto.Zero(daily)
	if err := m.unlockWithDaily(proj, daily); err != nil {
		m.setErr(err.Error())
		m.screen = screenProjects
	}
}

func (m *model) unlockWithDaily(proj string, daily []byte) error {
	v, err := vault.Open(m.cfg.VaultDir, proj)
	if err != nil {
		return err
	}
	slot, err := v.GetSlot(crypto.DailySlot)
	if err != nil {
		v.Close()
		return err
	}
	dek, err := crypto.UnwrapDEK(slot, daily)
	if err != nil {
		v.Close()
		return err
	}
	m.setOpenVault(proj, v, dek)
	m.screen = screenVault
	return nil
}

func (m *model) setOpenVault(proj string, v *vault.Vault, dek []byte) {
	m.lockVault()
	m.proj = proj
	m.v = v
	m.dek = dek
	targetEnv := m.wantEnv
	targetKey := m.wantKey
	m.wantEnv = ""
	m.wantKey = ""
	m.reloadEnvs(targetEnv)
	if targetKey != "" {
		for i, k := range m.keys {
			if k.Key == targetKey {
				m.keyIdx = i
				break
			}
		}
	}
	m.saveLast()
	m.setStatus(fmt.Sprintf("Opened %s", proj))
}

func (m *model) lockVault() {
	m.cleanupStagedBackup()
	m.cleanupPendingImport()
	if m.dek != nil {
		crypto.Zero(m.dek)
		m.dek = nil
	}
	if m.v != nil {
		_ = m.v.Close()
		m.v = nil
	}
	m.proj = ""
	m.envs = nil
	m.envIdx = 0
	m.keys = nil
	m.keyIdx = 0
	if m.editorInit {
		m.editor.Reset()
		m.editorEnv = ""
	}
}

func (m *model) cleanupStagedBackup() {
	if m.stagedBak != nil {
		m.stagedBak.Cleanup()
		m.stagedBak = nil
	}
}

func (m *model) cleanupPendingImport() {
	if m.pendingImport != nil {
		m.pendingImport.bv.Close()
		crypto.Zero(m.pendingImport.recv)
		m.pendingImport = nil
	}
}

func (m *model) reloadProjects() {
	projs, err := vault.ListProjects(m.cfg.VaultDir)
	if err != nil {
		m.setErr(err.Error())
		m.projects = nil
		return
	}
	m.projects = projs
	if m.projIdx >= len(m.projects) {
		m.projIdx = max(0, len(m.projects)-1)
	}
}

func (m *model) setFilePicker(dir string, showHidden bool) tea.Cmd {
	fp := filepicker.New()
	fp.CurrentDirectory = dir
	fp.ShowPermissions = true
	fp.ShowSize = true
	fp.ShowHidden = showHidden
	fp.FileAllowed = true
	fp.DirAllowed = false
	fp.AutoHeight = false
	fp.KeyMap.Back = key.NewBinding(key.WithKeys("h", "backspace", "left"), key.WithHelp("h", "back"))
	fp.Styles.Cursor = accentStyle
	fp.Styles.Selected = selRowStyle
	fp.Styles.Directory = accentStyle
	fp.Styles.EmptyDirectory = dimStyle.PaddingLeft(2).SetString("Empty directory.")
	fp.SetHeight(max(6, m.height-8))

	m.fp = fp
	m.fpReady = true
	return m.fp.Init()
}

func (m *model) openFileTree(pathIdx int) tea.Cmd {
	startDir := "."
	if typed := strings.TrimSpace(m.inputs[pathIdx].Value()); typed != "" {
		if st, err := os.Stat(typed); err == nil && st.IsDir() {
			startDir = typed
		} else if d := filepath.Dir(typed); d != "." {
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				startDir = d
			}
		}
	}
	if abs, err := filepath.Abs(startDir); err == nil {
		startDir = abs
	}

	m.fpPathIdx = pathIdx
	m.screen = screenFileTree
	return m.setFilePicker(startDir, true)
}

func (m *model) updateFileTree(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.screen = screenForm
		return m, textinput.Blink
	case ".":
		return m, m.setFilePicker(m.fp.CurrentDirectory, !m.fp.ShowHidden)
	}
	var cmd tea.Cmd
	m.fp, cmd = m.fp.Update(msg)
	if ok, path := m.fp.DidSelectFile(msg); ok {
		if m.fpPathIdx >= 0 && m.fpPathIdx < len(m.inputs) {
			m.inputs[m.fpPathIdx].SetValue(path)
			m.inputs[m.focusIdx].Blur()
			m.focusIdx = m.fpPathIdx
			m.inputs[m.focusIdx].Focus()
		}
		m.screen = screenForm
		return m, textinput.Blink
	}
	return m, cmd
}

func (m *model) openApplyEditor(env string) tea.Cmd {
	ta := textarea.New()
	ta.Placeholder = "ADD \"API_KEY\" \"value\"\nUPDATE \"DB_URL\" \"postgres://...\"\nSET \"FLAG\" \"true\"\nDELETE \"OLD_KEY\""
	ta.ShowLineNumbers = true
	ta.CharLimit = 0
	ta.SetWidth(max(40, m.width-8))
	ta.SetHeight(max(6, m.height-12))
	m.editor = ta
	m.editorEnv = env
	m.editorInit = true
	m.prevScreen = m.screen
	m.screen = screenApplyEditor
	return m.editor.Focus()
}

func (m *model) updateApplyEditor(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	closeEditor := func() {
		m.editor.Reset()
		m.editorEnv = ""
		m.screen = screenVault
	}
	switch msg.String() {
	case "esc":
		closeEditor()
		m.setStatus("Cancelled in-memory apply")
		return m, nil
	case "ctrl+s":
		raw := m.editor.Value()
		env := m.editorEnv
		dirs, err := apply.ParseReader(strings.NewReader(raw))
		if err != nil {
			m.setErr(err.Error())
			return m, nil
		}
		if len(dirs) == 0 {
			closeEditor()
			m.setStatus("No directives to apply")
			return m, nil
		}
		res, err := apply.Execute(m.v, m.dek, env, dirs)
		if err != nil {
			m.setErr(err.Error())
			return m, nil
		}
		closeEditor()
		m.reloadEnvs(env)
		m.saveLast()
		m.setStatus(fmt.Sprintf("Applied to %s: +%d ~%d =%d -%d", env, res.Added, res.Updated, res.Set, res.Deleted))
		return m, nil
	}
	var cmd tea.Cmd
	m.editor, cmd = m.editor.Update(msg)
	return m, cmd
}

func (m *model) reloadEnvs(prefer string) {
	if m.v == nil {
		m.envs = nil
		m.keys = nil
		return
	}
	envs, err := m.v.ListEnvs()
	if err != nil {
		m.setErr(err.Error())
		return
	}
	m.envs = envs
	if len(m.envs) == 0 {
		m.envIdx = 0
		m.keys = nil
		m.keyIdx = 0
		return
	}
	if prefer != "" {
		if idx := slices.Index(m.envs, prefer); idx != -1 {
			m.envIdx = idx
		}
	}
	if m.envIdx >= len(m.envs) {
		m.envIdx = len(m.envs) - 1
	}
	m.reloadKeys()
}

func (m *model) reloadKeys() {
	env := m.currentEnv()
	if m.v == nil || env == "" {
		m.keys = nil
		m.keyIdx = 0
		return
	}
	keys, err := m.v.ListKeys(env)
	if err != nil {
		m.setErr(err.Error())
		return
	}
	m.keys = keys
	if m.keyIdx >= len(m.keys) {
		m.keyIdx = max(0, len(m.keys)-1)
	}
}

func (m *model) currentEnv() string {
	if m.envIdx < 0 || m.envIdx >= len(m.envs) {
		return ""
	}
	return m.envs[m.envIdx]
}

func (m *model) currentKey() (vault.SecretEntry, bool) {
	if m.keyIdx < 0 || m.keyIdx >= len(m.keys) {
		return vault.SecretEntry{}, false
	}
	return m.keys[m.keyIdx], true
}

func (m *model) saveLast() {
	if m.proj == "" {
		return
	}
	env := m.currentEnv()
	if m.cfg.LastProject == m.proj && m.cfg.LastEnv == env {
		return
	}
	m.cfg.LastProject = m.proj
	m.cfg.LastEnv = env
	if err := config.Save(m.cfg); err != nil {
		m.setErr("Could not save last project: " + err.Error())
	}
}

func (m *model) showRecovery(title, key string) {
	m.recTitle = title
	m.recKey = key
	m.screen = screenRecovery
}

func (m *model) setStatus(msg string) {
	m.status = msg
	m.statusErr = false
}

func (m *model) setErr(msg string) {
	m.status = msg
	m.statusErr = true
}

func (m *model) runExport(expDir string) error {
	staged, err := vault.StageBackup(m.v, m.proj, expDir)
	if err != nil {
		return err
	}
	m.finishForm()
	if staged.Exists && staged.UpToDate {
		staged.Cleanup()
		m.setStatus("Backup already up to date: " + staged.Dest)
		return nil
	}
	commit := func() error {
		defer m.cleanupStagedBackup()
		if err := staged.Commit(); err != nil {
			return err
		}
		m.setStatus("Exported backup to " + staged.Dest)
		return nil
	}
	m.stagedBak = staged
	if !staged.Exists {
		if err := commit(); err != nil {
			m.setErr(err.Error())
		}
		return nil
	}
	m.openConfirm("Overwrite Backup", fmt.Sprintf("%s already exists and differs. Overwrite? (y/N)", staged.Dest), commit)
	m.confirmCancel = m.cleanupStagedBackup
	return nil
}

func (m *model) runImportBackup(bakPath string, recv []byte) error {
	proj, bv, envs, _, err := vault.InspectBackup(bakPath)
	if err != nil {
		crypto.Zero(recv)
		return err
	}
	exists := slices.Contains(m.projects, proj)
	if needsPassphrase(m.cfg) {
		m.cleanupPendingImport()
		m.pendingImport = &pendingImport{
			proj:   proj,
			bv:     bv,
			envs:   envs,
			recv:   recv,
			exists: exists,
		}
		openPassForm := func() {
			if exists {
				m.openForm(formImportBakPass, "Import Backup Passphrase", fmt.Sprintf("Enter passphrase for existing project %q.", proj), []fieldSpec{
					{label: "Passphrase", placeholder: "daily passphrase", secret: true},
				}, proj)
			} else {
				m.openForm(formImportBakPass, "Import Backup Passphrase", fmt.Sprintf("Set daily passphrase for %q.", proj), []fieldSpec{
					{label: "Passphrase", placeholder: "daily passphrase", secret: true},
					{label: "Confirm passphrase", placeholder: "repeat passphrase", secret: true},
				}, proj)
			}
		}
		m.finishForm()
		if exists {
			m.openConfirm(
				"Overwrite Project",
				fmt.Sprintf("Project %q already exists. Overwrite matching keys? (y/N)", proj),
				func() error {
					openPassForm()
					return nil
				},
			)
			m.confirmCancel = m.cleanupPendingImport
			return nil
		}
		openPassForm()
		return nil
	}

	doImport := func(exists bool) error {
		defer bv.Close()
		defer crypto.Zero(recv)
		res, err := vault.ImportBackup(m.cfg, bv, proj, exists, envs, recv)
		if err != nil {
			return err
		}
		m.reloadProjects()
		m.setStatus(fmt.Sprintf("Imported %d keys into %q", res.Count, proj))
		if !exists {
			if res.SavedKeyfile != "" {
				m.cfg.KeyfilePath = res.SavedKeyfile
			}
			m.finishForm()
			if res.ConfigErr != nil {
				m.setErr(fmt.Sprintf("Imported %d keys into %q, warning: %v", res.Count, proj, res.ConfigErr))
			}
			m.showRecovery(fmt.Sprintf("Imported %d keys into %q — new recovery key", res.Count, proj), res.Recovery)
		}
		return nil
	}

	if exists {
		m.finishForm()
		m.openConfirm(
			"Overwrite Project",
			fmt.Sprintf("Project %q already exists. Overwrite matching keys? (y/N)", proj),
			func() error { return doImport(true) },
		)
		m.confirmCancel = func() {
			bv.Close()
			crypto.Zero(recv)
		}
		return nil
	}
	return doImport(false)
}

func needsPassphrase(cfg config.Config) bool {
	return cfg.RequirePassphrase || cfg.UnlockMode == config.UnlockModePrompt
}

func formEnvNote(proj, env string) string {
	if env == "" {
		return fmt.Sprintf("Project %s — enter an environment name.", proj)
	}
	return fmt.Sprintf("Target: %s / %s (write-only).", proj, env)
}
