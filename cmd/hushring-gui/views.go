package main

import (
	"fmt"
	"strings"

	"github.com/gogpu/ui/core/checkbox"
	"github.com/gogpu/ui/core/dialog"
	"github.com/gogpu/ui/core/dropdown"
	"github.com/gogpu/ui/core/scrollview"
	"github.com/gogpu/ui/core/textfield"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/state"
	"github.com/gogpu/ui/theme/devtools"
	"github.com/gogpu/ui/widget"
)

const (
	colKeyW float32 = 180
	colUpdW float32 = 68
	colActW float32 = 196
	colGap  float32 = 12
	colPadX float32 = 16
)

type mockup struct {
	pt   devtools.Painters
	p    pal
	clip widget.ClipboardProvider

	projs   []proj
	projIdx int
	envIdx  int
	query   string

	projSlot *slot
	envSlot  *slot
	keySlot  *slot
	keyView  *scrollview.Widget
	scrollY  state.Signal[float32]
	hov      *hovScope
	status   state.Signal[string]
	search   *textfield.Widget
}

func newMockup(dt *devtools.Theme, clip widget.ClipboardProvider) *mockup {
	return &mockup{
		pt:       devtools.NewPainters(dt),
		p:        newPal(dt),
		clip:     clip,
		projs:    loadProjs(),
		projIdx:  0,
		envIdx:   2,
		projSlot: newSlot(nil),
		envSlot:  newSlot(nil),
		keySlot:  newSlot(nil),
		scrollY:  state.NewSignal[float32](0),
		status:   state.NewSignal(""),
	}
}

func (m *mockup) currProj() proj {
	return m.projs[m.projIdx]
}

func (m *mockup) curEnv() env {
	pr := m.currProj()
	if m.envIdx < 0 || m.envIdx >= len(pr.Envs) {
		return pr.Envs[0]
	}
	return pr.Envs[m.envIdx]
}

func (m *mockup) filtKeys() []key {
	e := m.curEnv()
	q := strings.ToLower(strings.TrimSpace(m.query))
	if q == "" {
		return e.Keys
	}
	out := make([]key, 0, len(e.Keys))
	for _, k := range e.Keys {
		if strings.Contains(strings.ToLower(k.Name), q) {
			out = append(out, k)
		}
	}
	return out
}

func (m *mockup) buildRoot() widget.Widget {
	m.syncProjs()
	m.syncEnvs()

	hdr := m.buildHdr()
	side := m.buildSide()
	main := m.buildMain()

	body := newRespSplit(side, newVDiv(m.p.bdr), main)

	m.hov = newHovScope(primitives.VBox(
		hdr,
		newHDiv(m.p.bdr),
		primitives.Expanded(body),
	).Background(m.p.bg), m.keyView)
	m.syncKeys()
	blk := &testBlock{p: m.p}
	blk.init(blk, m.hov)
	return blk
}

type testBlock struct {
	wrap
	shown bool
	p     pal
}

func (b *testBlock) Draw(ctx widget.Context, cv widget.Canvas) {
	b.wrap.Draw(ctx, cv)
	if b.shown || ctx.OverlayManager() == nil {
		return
	}
	b.shown = true
	dlg := dialog.New(
		dialog.Title("HushRing"),
		dialog.Content(primitives.Text("Test GUI. Do not use").FontSize(13).Bold().Color(b.p.txt)),
		dialog.DismissibleOpt(false),
		dialog.EscapeToCloseOpt(false),
		dialog.MaxWidth(360),
		dialog.PainterOpt(dlgPainter{p: b.p}),
	)
	dlg.Show(ctx)
}

func (m *mockup) buildHdr() widget.Widget {
	logo := newLogo(24, m.p.acc, m.p.hdrBg)
	ttl := primitives.Text("HushRing").FontSize(14).Bold().Color(m.p.txt)
	pl := newPill("WRITE-ONLY", m.p.acc, m.p.accSoft, m.p.acc.WithAlpha(0.32))

	setBtn := newBtn("Settings", btnNeu, m.p, func(ctx widget.Context) {
		m.showSettingsDlg(ctx)
	}).Height(26).PadX(10)

	lckBtn := newBtn("Lock", btnNeu, m.p, func(ctx widget.Context) {
		m.showLockDlg(ctx)
	}).Height(26).PadX(12)

	return newRow(
		logo,
		ttl,
		hideBelow(600, pl),
		hSpc(),
		setBtn,
		lckBtn,
	).Gap(10).PadLRTB(16, 20, 0).Height(46).Bg(m.p.hdrBg)
}

func (m *mockup) buildSide() widget.Widget {
	hdr := primitives.Box(
		primitives.Text("PROJECTS").FontSize(10).Bold().Color(m.p.txtDim),
	).PaddingXY(16, 12)

	newProjBtn := newBtn("New Project", btnNeu, m.p, func(ctx widget.Context) {
		m.showNewProjDlg(ctx)
	}).Height(30).Fill(true)

	ftr := primitives.VBox(
		newHDiv(m.p.bdr),
		primitives.VBox(
			newProjBtn,
			primitives.Text("~/.local/share/hushring").FontSize(10).Color(m.p.txtDim).Ellipsis(),
		).Padding(12).Gap(8),
	)

	projScroll := scrollview.New(
		primitives.Box(m.projSlot).PaddingXY(8, 0),
		scrollview.DirectionOpt(scrollview.Vertical),
		scrollview.PainterOpt(m.pt.Scrollbar),
	)

	return primitives.VBox(
		hdr,
		primitives.Expanded(projScroll),
		ftr,
	).Background(m.p.sideBg)
}

func (m *mockup) buildMain() widget.Widget {
	m.search = textfield.New(
		textfield.Placeholder("Search keys..."),
		textfield.InputTypeOpt(textfield.TypeSearch),
		textfield.PainterOpt(m.pt.TextField),
		textfield.OnChange(func(val string) {
			m.query = val
			m.syncKeys()
		}),
	)

	impBtn := newBtn("Import .env", btnGst, m.p, func(ctx widget.Context) {
		m.showImportDlg(ctx)
	}).Height(30).PadX(8)

	appBtn := newBtn("Apply .hrapply", btnGst, m.p, func(ctx widget.Context) {
		m.showApplyDlg(ctx)
	}).Height(30).PadX(8)

	addBtn := newBtn("Add Key", btnPri, m.p, func(ctx widget.Context) {
		m.showAddKeyDlg(ctx)
	}).Height(30).PadX(14)

	bar := newRow(
		flex(primitives.Box(m.search).Height(32)),
		impBtn,
		appBtn,
		addBtn,
	).Gap(8).PadXY(20, 12).Height(56).Bg(m.p.bg)

	tblHdr := newRow(
		primitives.Text("KEY NAME").FontSize(10).Bold().Color(m.p.txtDim).Ellipsis(),
		primitives.Text("REFERENCE").FontSize(10).Bold().Color(m.p.txtDim).Ellipsis(),
		primitives.Text("UPDATED").FontSize(10).Bold().Color(m.p.txtDim).Ellipsis(),
		primitives.Text("ACTIONS").FontSize(10).Bold().Color(m.p.txtDim).Ellipsis(),
	).Gap(colGap).PadXY(colPadX, 0).Height(30).Bg(m.p.surf).RespCols()

	m.keyView = scrollview.New(
		m.keySlot,
		scrollview.DirectionOpt(scrollview.Vertical),
		scrollview.ScrollYSignal(m.scrollY),
		scrollview.PainterOpt(m.pt.Scrollbar),
	)

	tbl := primitives.VBox(
		tblHdr,
		newHDiv(m.p.bdr),
		primitives.Expanded(m.keyView),
	).Background(m.p.bg).Rounded(6).BorderStyle(1, m.p.bdr)

	note := newRow(
		hideBelow(580, newPill("LOCKED VALUES", m.p.txtSec, m.p.surf, m.p.bdr)),
		flex(primitives.Text("Secret values are encrypted and never displayed in the UI.").FontSize(11).Color(m.p.txtDim).Ellipsis()),
	).Gap(8).Height(26)

	cnt := primitives.VBox(
		primitives.Expanded(tbl),
		note,
	).PaddingXY(20, 4).Gap(12)

	sb := m.buildStatus()

	return primitives.VBox(
		m.envSlot,
		newHDiv(m.p.bdr),
		bar,
		primitives.Expanded(cnt),
		newHDiv(m.p.bdr),
		sb,
	).Background(m.p.bg)
}

func (m *mockup) buildStatus() widget.Widget {
	l := flex(primitives.Text("").ContentSignal(m.status.AsReadonly()).FontSize(11).Color(m.p.txtSec).Ellipsis())
	r := hideBelow(540, primitives.Text("Unlock: auto").FontSize(11).Color(m.p.txtDim))
	return newRow(
		l,
		r,
	).Gap(12).PadXY(20, 0).Height(30).Bg(m.p.hdrBg)
}

func (m *mockup) syncProjs() {
	rows := make([]widget.Widget, 0, len(m.projs))
	for i, pr := range m.projs {
		idx := i
		rows = append(rows, newProjItem(pr.Name, pr.totalKeys(), i == m.projIdx, m.p, func() {
			if m.projIdx == idx {
				return
			}
			m.projIdx = idx
			m.envIdx = 0
			m.syncProjs()
			m.syncEnvs()
			m.syncKeys()
		}))
	}
	m.projSlot.Set(primitives.VBox(rows...).Gap(3))
}

func (m *mockup) syncEnvs() {
	pr := m.currProj()
	its := make([]widget.Widget, 0, len(pr.Envs)+3)
	for i, e := range pr.Envs {
		idx := i
		its = append(its, newEnvTab(e.Name, len(e.Keys), i == m.envIdx, m.p, func() {
			if m.envIdx == idx {
				return
			}
			m.envIdx = idx
			m.syncEnvs()
			m.syncKeys()
		}))
	}
	addEnv := newBtn("Add Env", btnGst, m.p, func(ctx widget.Context) {
		m.showAddEnvDlg(ctx)
	}).Height(26).PadX(10)
	its = append(its, addEnv, hSpc())

	db := hideBelow(680, primitives.Text(pr.Name+".db").FontSize(11).Color(m.p.txtDim).Ellipsis())
	its = append(its, db)

	m.envSlot.Set(
		newRow(its...).Gap(2).PadLRTB(12, 20, 0).Height(42).Bg(m.p.surf),
	)
}

func (m *mockup) syncKeys() {
	m.scrollY.Set(0)
	pr := m.currProj()
	e := m.curEnv()
	ks := m.filtKeys()

	if len(ks) == 0 {
		emp := primitives.VBox(
			primitives.Text("No matching keys").FontSize(13).Bold().Color(m.p.txtSec),
			primitives.Text("Try clearing the search filter or add a new write-only key.").FontSize(12).Color(m.p.txtDim),
		).Padding(28).Gap(6).CrossAlign(primitives.CrossAxisCenter)
		m.keySlot.Set(emp)
		if m.hov != nil {
			m.hov.SetRows(nil)
		}
		m.status.Set(fmt.Sprintf("Status: 0 keys shown in %s / %s (write-only)", pr.Name, e.Name))
		return
	}

	rows := make([]widget.Widget, 0, len(ks))
	kRows := make([]*keyRow, 0, len(ks))
	for _, k := range ks {
		kn := k.Name
		uri := fmt.Sprintf("hush://%s/%s/%s", pr.Name, e.Name, kn)

		cpyBtn := newBtn("Copy Ref", btnNeu, m.p, func(_ widget.Context) {
			if m.clip == nil {
				m.status.Set("Clipboard unavailable")
				return
			}
			if err := m.clip.ClipboardWrite(uri); err != nil {
				m.status.Set("Copy failed: " + err.Error())
				return
			}
			m.status.Set("Copied " + uri + " to clipboard")
		}).Height(25).PadX(10).Font(11)

		updBtn := newBtn("Update", btnNeu, m.p, func(ctx widget.Context) {
			m.showUpdKeyDlg(ctx, kn)
		}).Height(25).PadX(10).Font(11)

		delBtn := newBtn("Delete", btnDng, m.p, func(ctx widget.Context) {
			m.showDelKeyDlg(ctx, kn)
		}).Height(25).PadX(10).Font(11)

		r := newRow(
			newRow(
				newKeyIcon(m.p.acc),
				flex(primitives.Text(kn).FontSize(13).Bold().Color(m.p.txt).Ellipsis()),
			).Gap(8),
			primitives.Text(uri).FontSize(12).Color(m.p.txtSec).Ellipsis(),
			primitives.Text(k.UpdAt).FontSize(11).Color(m.p.txtDim).Ellipsis(),
			primitives.Box(
				newRow(cpyBtn, updBtn, delBtn).Gap(6),
			),
		).Gap(colGap).PadXY(colPadX, 0).Height(46).RespCols()

		kr := newKeyRow(r, m.p)
		rows = append(rows, kr)
		kRows = append(kRows, kr)
	}

	m.keySlot.Set(primitives.VBox(rows...))
	if m.hov != nil {
		m.hov.SetRows(kRows)
	}

	if strings.TrimSpace(m.query) != "" {
		m.status.Set(fmt.Sprintf("Status: %d of %d keys in %s / %s (write-only)", len(ks), len(e.Keys), pr.Name, e.Name))
	} else {
		m.status.Set(fmt.Sprintf("Status: %d keys in %s / %s (write-only)", len(e.Keys), pr.Name, e.Name))
	}
}

func (m *mockup) field(lbl string, w widget.Widget) widget.Widget {
	return primitives.VBox(
		primitives.Text(lbl).FontSize(11).Bold().Color(m.p.txtSec),
		primitives.Box(w).Height(34),
	).Gap(5)
}

func (m *mockup) showAddKeyDlg(ctx widget.Context) {
	e := m.curEnv()
	pr := m.currProj()

	kf := textfield.New(
		textfield.Placeholder("e.g. STRIPE_SECRET_KEY"),
		textfield.PainterOpt(m.pt.TextField),
	)
	vf := textfield.New(
		textfield.Placeholder("Secret value (write-only)"),
		textfield.InputTypeOpt(textfield.TypePassword),
		textfield.PainterOpt(m.pt.TextField),
	)

	cnt := primitives.VBox(
		primitives.Text(fmt.Sprintf("Target: %s / %s  (mockup - not persisted)", pr.Name, e.Name)).FontSize(11).Color(m.p.txtDim),
		m.field("Key Name", kf),
		m.field("Secret Value", vf),
	).Gap(12)

	dlg := dialog.New(
		dialog.Title("Add Secret Key"),
		dialog.Content(cnt),
		dialog.MaxWidth(440),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Cancel", Variant: dialog.VariantTextOnly},
			dialog.Action{Label: "Add Key", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}

func (m *mockup) showUpdKeyDlg(ctx widget.Context, kn string) {
	e := m.curEnv()
	pr := m.currProj()

	kf := textfield.New(
		textfield.InitialValue(kn),
		textfield.Disabled(true),
		textfield.PainterOpt(m.pt.TextField),
	)
	vf := textfield.New(
		textfield.Placeholder("Enter new secret value"),
		textfield.InputTypeOpt(textfield.TypePassword),
		textfield.PainterOpt(m.pt.TextField),
	)

	cnt := primitives.VBox(
		primitives.Text(fmt.Sprintf("Existing value in %s / %s is hidden (write-only).", pr.Name, e.Name)).FontSize(11).Color(m.p.txtDim),
		m.field("Key Name (locked)", kf),
		m.field("New Value", vf),
	).Gap(12)

	dlg := dialog.New(
		dialog.Title("Update Secret"),
		dialog.Content(cnt),
		dialog.MaxWidth(440),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Cancel", Variant: dialog.VariantTextOnly},
			dialog.Action{Label: "Update", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}

func (m *mockup) showDelKeyDlg(ctx widget.Context, kn string) {
	e := m.curEnv()
	pr := m.currProj()

	cnt := primitives.VBox(
		primitives.Text(fmt.Sprintf("Delete %s from %s / %s?", kn, pr.Name, e.Name)).FontSize(13).Bold().Color(m.p.txt),
		primitives.VBox(
			primitives.Text("Any .env referencing this secret will fail closed").FontSize(12).Color(m.p.txtSec),
			primitives.Text("hush://"+pr.Name+"/"+e.Name+"/"+kn).FontSize(11).Color(m.p.txtDim).Ellipsis(),
		).Gap(3),
	).Gap(8)

	dlg := dialog.New(
		dialog.Title("Delete Key"),
		dialog.Content(cnt),
		dialog.MaxWidth(430),
		dialog.PainterOpt(dlgPainter{p: m.p, dng: true}),
		dialog.Actions(
			dialog.Action{Label: "Cancel", Variant: dialog.VariantOutlined},
			dialog.Action{Label: "Delete", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}

func (m *mockup) showNewProjDlg(ctx widget.Context) {
	nf := textfield.New(
		textfield.Placeholder("e.g. my-service"),
		textfield.PainterOpt(m.pt.TextField),
	)

	recBox := primitives.VBox(
		primitives.Text("SLOT 2 RECOVERY KEY  (SHOWN ONCE)").FontSize(10).Bold().Color(m.p.warn),
		newRow(
			flex(primitives.Text("HVREC-DEMO-XXXX-XXXX-XXXX").FontSize(12).Bold().Color(m.p.txt)),
			newBtn("Copy", btnNeu, m.p, nil).Height(24).PadX(10).Font(11),
		).Gap(8),
	).Padding(12).Gap(6).Background(m.p.warnSft).Rounded(6).BorderStyle(1, m.p.warnBdr)

	okCB := checkbox.New(
		checkbox.LabelOpt("I have saved this recovery key offline"),
		checkbox.PainterOpt(m.pt.Checkbox),
	)

	cnt := primitives.VBox(
		m.field("Project Name", nf),
		recBox,
		okCB,
		primitives.Text("Creates vaults/<project>.db with DEK + Slot 1 + Slot 2 (mockup only).").FontSize(11).Color(m.p.txtDim),
	).Gap(12)

	dlg := dialog.New(
		dialog.Title("New Project Vault"),
		dialog.Content(cnt),
		dialog.MaxWidth(460),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Cancel", Variant: dialog.VariantTextOnly},
			dialog.Action{Label: "Create Vault", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}

func (m *mockup) showAddEnvDlg(ctx widget.Context) {
	pr := m.currProj()
	ef := textfield.New(
		textfield.Placeholder("e.g. preview, qa, prod"),
		textfield.PainterOpt(m.pt.TextField),
	)
	cnt := primitives.VBox(
		primitives.Text(fmt.Sprintf("Add an environment tab to %s.db (mockup only).", pr.Name)).FontSize(11).Color(m.p.txtDim),
		m.field("Environment Name", ef),
	).Gap(12)

	dlg := dialog.New(
		dialog.Title("Add Environment"),
		dialog.Content(cnt),
		dialog.MaxWidth(400),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Cancel", Variant: dialog.VariantTextOnly},
			dialog.Action{Label: "Add Env", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}

func (m *mockup) showDropDlg(ctx widget.Context, ttl, l1, l2, l3 string) {
	dz := primitives.VBox(
		primitives.Text(l1).FontSize(13).Bold().Color(m.p.txt),
		primitives.Text(l2).FontSize(11).Color(m.p.txtSec),
		primitives.Text(l3).FontSize(11).Color(m.p.txtDim),
	).Padding(22).Gap(6).Background(m.p.inBg).Rounded(6).BorderStyle(1, m.p.bdrStr).CrossAlign(primitives.CrossAxisCenter)

	dlg := dialog.New(
		dialog.Title(ttl),
		dialog.Content(dz),
		dialog.MaxWidth(440),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Cancel", Variant: dialog.VariantTextOnly},
			dialog.Action{Label: "Browse", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}

func (m *mockup) showImportDlg(ctx widget.Context) {
	pr := m.currProj()
	e := m.curEnv()
	m.showDropDlg(
		ctx,
		"Import .env",
		"Drop a .env file here or choose from disk",
		fmt.Sprintf("Target: %s / %s", pr.Name, e.Name),
		"Refuses import if any value contains a hush:// reference.",
	)
}

const defaultHVApplySample = `ADD "STRIPE_KEY" "sk_demo_123"
UPDATE "DB_URL" "postgres://new-host/app"
SET "FEATURE_FLAG" "true"
DELETE "JWT_SECRET" "ignored"`

func (m *mockup) showApplyDlg(ctx widget.Context) {
	pr := m.currProj()
	e := m.curEnv()
	projIdx := m.projIdx
	envIdx := m.envIdx

	validSlot := newSlot(nil)
	renderValidation := func(res hvParseResult) {
		switch {
		case res.FirstErr != "":
			validSlot.Set(
				primitives.Text(res.FirstErr).FontSize(11).Color(m.p.dng).Ellipsis(),
			)
		case len(res.Directives) == 0:
			validSlot.Set(
				primitives.Text(`Syntax: <DIRECTIVE> "<key>" "<value>"`).FontSize(11).Color(m.p.txtDim).Ellipsis(),
			)
		default:
			msg := fmt.Sprintf("%d directive(s) valid  (%s)", len(res.Directives), hvCountsSummary(res.Counts))
			validSlot.Set(
				primitives.Text(msg).FontSize(11).Color(m.p.acc).Ellipsis(),
			)
		}
	}

	ed := newCodeEditor(defaultHVApplySample, m.p, m.clip, func(_ string, res hvParseResult) {
		renderValidation(res)
	})
	renderValidation(ed.Parsed())

	filePick := newRow(
		flex(primitives.VBox(
			primitives.Text("Drop a .hrapply file here or choose from disk").FontSize(12).Bold().Color(m.p.txt).Ellipsis(),
			primitives.Text(fmt.Sprintf("Target vault: %s.db  (single atomic transaction)", pr.Name)).FontSize(11).Color(m.p.txtDim).Ellipsis(),
		).Gap(2)),
		newBtn("Browse", btnNeu, m.p, func(_ widget.Context) {
			m.status.Set("File picker unavailable in mockup")
		}).Height(28).PadX(12).Font(11),
	).Gap(10).PadXY(14, 10)

	dropZone := primitives.Box(filePick).Background(m.p.inBg).Rounded(6).BorderStyle(1, m.p.bdrStr)

	cnt := primitives.VBox(
		primitives.Text(fmt.Sprintf("Target: %s / %s  (atomic in-memory mockup — values are never displayed)", pr.Name, e.Name)).FontSize(11).Color(m.p.txtDim).Ellipsis(),
		ed,
		validSlot,
		newHDiv(m.p.bdr),
		dropZone,
	).Gap(10)

	maxH := float32(560)
	if ctx != nil && ctx.WindowSize().Height > 0 {
		maxH = max(240, ctx.WindowSize().Height*0.90)
	}

	dlg := dialog.New(
		dialog.Title("Apply .hrapply"),
		dialog.Content(cnt),
		dialog.MaxWidth(620),
		dialog.MaxHeight(maxH),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Cancel", Variant: dialog.VariantTextOnly},
			dialog.Action{
				Label:   "Apply",
				Variant: dialog.VariantFilled,
				Default: true,
				OnClick: func() {
					res := ed.Parsed()
					if res.FirstErr != "" {
						m.status.Set("Apply aborted — " + res.FirstErr)
						return
					}
					if len(res.Directives) == 0 {
						m.status.Set("Apply skipped — no directives entered")
						return
					}
					targetEnv := &m.projs[projIdx].Envs[envIdx]
					next, summary, err := applyHVToEnv(targetEnv.Keys, res.Directives)
					if err != nil {
						m.status.Set("Apply rolled back — " + err.Error())
						return
					}
					targetEnv.Keys = next
					m.syncProjs()
					m.syncEnvs()
					m.syncKeys()
					m.status.Set(fmt.Sprintf("Applied to %s / %s (%s)", m.projs[projIdx].Name, targetEnv.Name, summary))
				},
			},
		),
	)
	dlg.Show(ctx)
	ctx.RequestFocus(ed)
}

func (m *mockup) showSettingsDlg(ctx widget.Context) {
	vDir := textfield.New(
		textfield.InitialValue(cfg.VaultsDir),
		textfield.PainterOpt(m.pt.TextField),
	)
	uMode := dropdown.New(
		dropdown.Items("auto", "keyring", "keyfile", "env", "prompt"),
		dropdown.Selected(0),
		dropdown.PainterOpt(m.pt.Dropdown),
	)
	kfPath := textfield.New(
		textfield.InitialValue(cfg.KeyfilePath),
		textfield.PainterOpt(m.pt.TextField),
	)
	mkEnv := textfield.New(
		textfield.InitialValue(cfg.MasterKeyEnv),
		textfield.PainterOpt(m.pt.TextField),
	)
	defEnv := textfield.New(
		textfield.InitialValue(cfg.DefaultEnv),
		textfield.PainterOpt(m.pt.TextField),
	)
	failCls := checkbox.New(
		checkbox.LabelOpt("Fail closed if any hush:// key cannot be decrypted"),
		checkbox.Checked(cfg.FailClosed),
		checkbox.PainterOpt(m.pt.Checkbox),
	)
	reqPass := checkbox.New(
		checkbox.LabelOpt("Always require interactive passphrase prompt"),
		checkbox.Checked(cfg.RequirePass),
		checkbox.PainterOpt(m.pt.Checkbox),
	)

	cnt := primitives.VBox(
		primitives.Text("Preview of ~/.config/hushring/config.toml (mockup - not saved).").FontSize(11).Color(m.p.txtDim).Ellipsis(),
		m.field("vaults_dir", vDir),
		m.field("unlock_mode", uMode),
		m.field("keyfile_path", kfPath),
		newRow(
			flex(m.field("master_key_env", mkEnv)),
			flex(m.field("default_env", defEnv)),
		).Gap(10),
		failCls,
		reqPass,
	).Gap(10)

	svH := float32(360)
	maxH := float32(560)
	if ctx != nil && ctx.WindowSize().Height > 0 {
		wh := ctx.WindowSize().Height
		maxH = max(240, wh*0.90)
		svH = max(120, min(380, maxH-140))
	}
	sv := scrollview.New(
		cnt,
		scrollview.DirectionOpt(scrollview.Vertical),
		scrollview.PainterOpt(m.pt.Scrollbar),
	)

	dlg := dialog.New(
		dialog.Title("Settings"),
		dialog.Content(primitives.Box(sv).Height(svH)),
		dialog.MaxWidth(480),
		dialog.MaxHeight(maxH),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Close", Variant: dialog.VariantOutlined},
			dialog.Action{Label: "Save", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}

func (m *mockup) showLockDlg(ctx widget.Context) {
	cnt := primitives.VBox(
		primitives.Text("In-memory DEKs cleared.").FontSize(13).Bold().Color(m.p.txt),
		primitives.VBox(
			primitives.Text("Mockup preview of the Lock action. In v1, this wipes").FontSize(12).Color(m.p.txtSec),
			primitives.Text("unlocked keys held in memory until the next unlock.").FontSize(12).Color(m.p.txtSec),
		).Gap(3),
	).Gap(10)

	dlg := dialog.New(
		dialog.Title("Vault Locked"),
		dialog.Content(cnt),
		dialog.MaxWidth(420),
		dialog.PainterOpt(dlgPainter{p: m.p}),
		dialog.Actions(
			dialog.Action{Label: "Unlock", Variant: dialog.VariantFilled, Default: true},
		),
	)
	dlg.Show(ctx)
}
