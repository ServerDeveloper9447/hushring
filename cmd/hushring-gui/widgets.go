package main

import (
	"math"
	"strconv"

	"github.com/gogpu/ui/core/dialog"
	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/theme/devtools"
	"github.com/gogpu/ui/widget"
)

type pal struct {
	bg      widget.Color
	sideBg  widget.Color
	hdrBg   widget.Color
	surf    widget.Color
	surfHov widget.Color
	surfAct widget.Color
	btnHov  widget.Color
	btnPrs  widget.Color
	inBg    widget.Color
	bdr     widget.Color
	bdrStr  widget.Color
	txt     widget.Color
	txtSec  widget.Color
	txtDim  widget.Color
	acc     widget.Color
	accHov  widget.Color
	accSoft widget.Color
	onAcc   widget.Color
	dng     widget.Color
	dngSoft widget.Color
	dngBdr  widget.Color
	warn    widget.Color
	warnSft widget.Color
	warnBdr widget.Color
}

func newPal(dt *devtools.Theme) pal {
	cs := dt.Colors
	act := widget.Hex(0x31353C)
	return pal{
		bg:      cs.Background,
		sideBg:  widget.Hex(0x23252A),
		hdrBg:   widget.Hex(0x27282E),
		surf:    cs.Surface,
		surfHov: widget.Hex(0x2A2D33),
		surfAct: act,
		btnHov:  act.Lerp(widget.ColorWhite, 0.08),
		btnPrs:  act.Lerp(widget.ColorBlack, 0.14),
		inBg:    cs.InputBackground,
		bdr:     cs.Border,
		bdrStr:  cs.BorderStrong,
		txt:     cs.OnSurface,
		txtSec:  cs.OnSurfaceSecondary,
		txtDim:  cs.OnSurfaceDisabled,
		acc:     cs.Primary,
		accHov:  cs.PrimaryHover,
		accSoft: cs.Primary.WithAlpha(0.16),
		onAcc:   widget.ColorWhite,
		dng:     cs.Error,
		dngSoft: cs.Error.WithAlpha(0.12),
		dngBdr:  cs.Error.WithAlpha(0.42),
		warn:    cs.Warning,
		warnSft: cs.Warning.WithAlpha(0.12),
		warnBdr: cs.Warning.WithAlpha(0.42),
	}
}

func setBounds(w widget.Widget, r geometry.Rect) {
	if s, ok := w.(interface{ SetBounds(geometry.Rect) }); ok {
		s.SetBounds(r)
	}
}

func getBounds(w widget.Widget) geometry.Rect {
	if g, ok := w.(interface{ Bounds() geometry.Rect }); ok {
		return g.Bounds()
	}
	return geometry.Rect{}
}

func setParent(ch, p widget.Widget) {
	if s, ok := ch.(interface{ SetParent(widget.Widget) }); ok {
		s.SetParent(p)
	}
}

type wrap struct {
	widget.WidgetBase
	ch widget.Widget
}

func (w *wrap) init(self, ch widget.Widget) {
	w.SetSelf(self)
	w.SetVisible(true)
	w.SetEnabled(true)
	w.set(ch)
}

func (w *wrap) set(ch widget.Widget) {
	if w.ch != nil {
		setParent(w.ch, nil)
	}
	w.ch = ch
	if ch != nil {
		setParent(ch, w)
	}
}

func (w *wrap) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	if w.ch == nil {
		sz := c.Constrain(geometry.Sz(0, 0))
		w.SetBounds(geometry.FromPointSize(w.Position(), sz))
		return sz
	}
	sz := widget.LayoutChild(w.ch, ctx, c)
	setBounds(w.ch, geometry.FromPointSize(geometry.Pt(0, 0), sz))
	w.SetBounds(geometry.FromPointSize(w.Position(), sz))
	return sz
}

func (w *wrap) Draw(ctx widget.Context, cv widget.Canvas) {
	if !w.IsVisible() || w.ch == nil {
		return
	}
	cv.PushTransform(w.Bounds().Min)
	widget.StampScreenOrigin(w.ch, cv)
	widget.DrawChild(w.ch, ctx, cv)
	cv.PopTransform()
}

func (w *wrap) Event(ctx widget.Context, e event.Event) bool {
	if !w.IsVisible() || !w.IsEnabled() || w.ch == nil {
		return false
	}
	if me, ok := e.(*event.MouseEvent); ok {
		loc := *me
		loc.Position = me.Position.Sub(w.Bounds().Min)
		return w.ch.Event(ctx, &loc)
	}
	if we, ok := e.(*event.WheelEvent); ok {
		loc := *we
		loc.Position = we.Position.Sub(w.Bounds().Min)
		return w.ch.Event(ctx, &loc)
	}
	return w.ch.Event(ctx, e)
}

func (w *wrap) Children() []widget.Widget {
	if w.ch == nil {
		return nil
	}
	return []widget.Widget{w.ch}
}

type slot struct{ wrap }

func newSlot(ch widget.Widget) *slot {
	s := &slot{}
	s.init(s, ch)
	return s
}

func (s *slot) Set(ch widget.Widget) {
	s.set(ch)
	s.MarkNeedsLayout()
	s.SetNeedsRedraw(true)
}

type flexW struct{ wrap }

func flex(ch widget.Widget) *flexW {
	f := &flexW{}
	f.init(f, ch)
	return f
}

type cRow struct {
	widget.WidgetBase
	kids     []widget.Widget
	gap      float32
	padL     float32
	padR     float32
	padY     float32
	h        float32
	bg       widget.Color
	respCols bool
	vis      []bool
}

func newRow(kids ...widget.Widget) *cRow {
	r := &cRow{kids: kids, vis: make([]bool, len(kids))}
	for i := range r.vis {
		r.vis[i] = true
	}
	r.SetSelf(r)
	r.SetVisible(true)
	r.SetEnabled(true)
	for _, ch := range kids {
		setParent(ch, r)
	}
	return r
}

func (r *cRow) Gap(v float32) *cRow { r.gap = v; return r }
func (r *cRow) PadXY(x, y float32) *cRow {
	r.padL, r.padR, r.padY = x, x, y
	return r
}
func (r *cRow) PadLRTB(l, rt, y float32) *cRow {
	r.padL, r.padR, r.padY = l, rt, y
	return r
}
func (r *cRow) Height(v float32) *cRow  { r.h = v; return r }
func (r *cRow) Bg(c widget.Color) *cRow { r.bg = c; return r }
func (r *cRow) RespCols() *cRow         { r.respCols = true; return r }

func (r *cRow) layoutRespCols(ctx widget.Context, c geometry.Constraints) geometry.Size {
	avW := c.MaxWidth - r.padL - r.padR
	if avW < 0 {
		avW = 0
	}
	avH := c.MaxHeight - r.padY*2
	if r.h > 0 {
		avH = r.h - r.padY*2
	}
	if avH < 0 {
		avH = 0
	}

	showUpd := avW >= 620
	showRef := avW >= 440

	r.vis[0], r.vis[1], r.vis[2], r.vis[3] = true, showRef, showUpd, true

	gaps := 1
	if showRef {
		gaps++
	}
	if showUpd {
		gaps++
	}
	gapTotal := r.gap * float32(gaps)
	usable := avW - gapTotal
	if usable < 0 {
		usable = 0
	}

	actW := colActW
	if usable < 300 {
		actW = max(120, usable*0.56)
	}
	if actW > usable {
		actW = usable
	}

	var updW, keyW, refW float32
	switch {
	case showUpd && showRef:
		updW = colUpdW
		keyW = max(110, min(colKeyW, (usable-actW-updW)*0.34))
		refW = max(0, usable-keyW-updW-actW)
	case showRef:
		keyW = max(100, min(164, (usable-actW)*0.36))
		refW = max(0, usable-keyW-actW)
	default:
		keyW = max(0, usable-actW)
	}

	widths := [4]float32{keyW, refW, updW, actW}
	var szs [4]geometry.Size
	var maxH float32
	for i := range 4 {
		ch := r.kids[i]
		if !r.vis[i] {
			setBounds(ch, geometry.Rect{})
			continue
		}
		w := widths[i]
		cc := geometry.Constraints{MinWidth: w, MaxWidth: w, MaxHeight: avH}
		sz := widget.LayoutChild(ch, ctx, cc)
		sz.Width = w
		szs[i] = sz
		if sz.Height > maxH {
			maxH = sz.Height
		}
	}

	rowH := maxH + r.padY*2
	cntH := maxH
	if r.h > 0 {
		rowH = r.h
		cntH = rowH - r.padY*2
	}

	x := r.padL
	visCount := 0
	for i := range 4 {
		if !r.vis[i] {
			continue
		}
		if visCount > 0 {
			x += r.gap
		}
		sz := szs[i]
		y := r.padY + (cntH-sz.Height)/2
		if y < r.padY {
			y = r.padY
		}
		setBounds(r.kids[i], geometry.FromPointSize(geometry.Pt(x, y), sz))
		x += sz.Width
		visCount++
	}

	rowW := x + r.padR
	if c.HasBoundedWidth() {
		rowW = c.MaxWidth
	}
	res := c.Constrain(geometry.Sz(rowW, rowH))
	r.SetBounds(geometry.FromPointSize(r.Position(), res))
	return res
}

func (r *cRow) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	if r.respCols && len(r.kids) == 4 {
		return r.layoutRespCols(ctx, c)
	}

	avW := c.MaxWidth - r.padL - r.padR
	if avW < 0 {
		avW = 0
	}
	avH := c.MaxHeight - r.padY*2
	if r.h > 0 {
		avH = r.h - r.padY*2
	}
	if avH < 0 {
		avH = 0
	}

	n := len(r.kids)
	if len(r.vis) != n {
		r.vis = make([]bool, n)
	}
	szs := make([]geometry.Size, n)
	flexN := 0
	visN := 0
	var fixW, maxH float32

	for i, ch := range r.kids {
		r.vis[i] = true
		if _, ok := ch.(*flexW); ok {
			flexN++
			visN++
			continue
		}
		cc := geometry.Constraints{MaxWidth: avW, MaxHeight: avH}
		sz := widget.LayoutChild(ch, ctx, cc)
		szs[i] = sz
		if sz.Width == 0 && sz.Height == 0 {
			r.vis[i] = false
			continue
		}
		visN++
		fixW += sz.Width
		if sz.Height > maxH {
			maxH = sz.Height
		}
	}

	var gapW float32
	if visN > 1 {
		gapW = r.gap * float32(visN-1)
	}

	var fW float32
	if flexN > 0 && c.HasBoundedWidth() {
		fW = (avW - fixW - gapW) / float32(flexN)
		if fW < 0 {
			fW = 0
		}
	}

	for i, ch := range r.kids {
		if _, ok := ch.(*flexW); !ok {
			continue
		}
		cc := geometry.Constraints{MinWidth: fW, MaxWidth: fW, MaxHeight: avH}
		sz := widget.LayoutChild(ch, ctx, cc)
		szs[i] = sz
		if sz.Height > maxH {
			maxH = sz.Height
		}
	}

	cntH := maxH
	rowH := cntH + r.padY*2
	if r.h > 0 {
		rowH = r.h
		cntH = rowH - r.padY*2
	}

	x := r.padL
	placed := 0
	for i, ch := range r.kids {
		if !r.vis[i] {
			setBounds(ch, geometry.Rect{})
			continue
		}
		if placed > 0 {
			x += r.gap
		}
		sz := szs[i]
		y := r.padY + (cntH-sz.Height)/2
		if y < r.padY {
			y = r.padY
		}
		setBounds(ch, geometry.FromPointSize(geometry.Pt(x, y), sz))
		x += sz.Width
		placed++
	}

	rowW := x + r.padR
	if c.HasBoundedWidth() && flexN > 0 {
		rowW = c.MaxWidth
	}
	res := c.Constrain(geometry.Sz(rowW, rowH))
	r.SetBounds(geometry.FromPointSize(r.Position(), res))
	return res
}

func (r *cRow) Draw(ctx widget.Context, cv widget.Canvas) {
	if !r.IsVisible() {
		return
	}
	b := r.Bounds()
	if !r.bg.IsTransparent() {
		cv.DrawRect(b, r.bg)
	}
	cv.PushClip(b)
	cv.PushTransform(b.Min)
	for i, ch := range r.kids {
		if i < len(r.vis) && !r.vis[i] {
			continue
		}
		widget.StampScreenOrigin(ch, cv)
		widget.DrawChild(ch, ctx, cv)
	}
	cv.PopTransform()
	cv.PopClip()
}

func (r *cRow) Event(ctx widget.Context, e event.Event) bool {
	if !r.IsVisible() || !r.IsEnabled() {
		return false
	}
	if me, ok := e.(*event.MouseEvent); ok {
		loc := *me
		loc.Position = me.Position.Sub(r.Bounds().Min)
		for i := len(r.kids) - 1; i >= 0; i-- {
			if i < len(r.vis) && !r.vis[i] {
				continue
			}
			ch := r.kids[i]
			if getBounds(ch).Contains(loc.Position) {
				if ch.Event(ctx, &loc) {
					return true
				}
			}
		}
		return false
	}
	for i := len(r.kids) - 1; i >= 0; i-- {
		if i < len(r.vis) && !r.vis[i] {
			continue
		}
		if r.kids[i].Event(ctx, e) {
			return true
		}
	}
	return false
}

func (r *cRow) Children() []widget.Widget { return r.kids }

type whenMinWin struct {
	wrap
	minW float32
	show bool
}

func hideBelow(minW float32, ch widget.Widget) *whenMinWin {
	w := &whenMinWin{minW: minW, show: true}
	w.init(w, ch)
	return w
}

func (w *whenMinWin) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	winW := ctx.WindowSize().Width
	w.show = winW == 0 || winW >= w.minW
	if !w.show || w.ch == nil {
		sz := c.Constrain(geometry.Sz(0, 0))
		w.SetBounds(geometry.FromPointSize(w.Position(), sz))
		return sz
	}
	return w.wrap.Layout(ctx, c)
}

func (w *whenMinWin) Draw(ctx widget.Context, cv widget.Canvas) {
	if !w.show {
		return
	}
	w.wrap.Draw(ctx, cv)
}

func (w *whenMinWin) Event(ctx widget.Context, e event.Event) bool {
	if !w.show {
		return false
	}
	return w.wrap.Event(ctx, e)
}

type respSplit struct {
	widget.WidgetBase
	side widget.Widget
	div  widget.Widget
	main widget.Widget
}

func newRespSplit(side, div, main widget.Widget) *respSplit {
	s := &respSplit{side: side, div: div, main: main}
	s.SetSelf(s)
	s.SetVisible(true)
	s.SetEnabled(true)
	for _, ch := range []widget.Widget{side, div, main} {
		setParent(ch, s)
	}
	return s
}

func (s *respSplit) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	w := c.MaxWidth
	h := c.MaxHeight
	if w == geometry.Infinity {
		w = 980
	}
	if h == geometry.Infinity {
		h = 574
	}
	sideW := max(128, min(216, w*0.22))
	if sideW > w*0.36 {
		sideW = max(96, w*0.36)
	}
	mainW := max(0, w-sideW-1)

	ssz := widget.LayoutChild(s.side, ctx, geometry.Tight(geometry.Sz(sideW, h)))
	dsz := widget.LayoutChild(s.div, ctx, geometry.Tight(geometry.Sz(1, h)))
	msz := widget.LayoutChild(s.main, ctx, geometry.Tight(geometry.Sz(mainW, h)))

	setBounds(s.side, geometry.FromPointSize(geometry.Pt(0, 0), ssz))
	setBounds(s.div, geometry.FromPointSize(geometry.Pt(sideW, 0), dsz))
	setBounds(s.main, geometry.FromPointSize(geometry.Pt(sideW+1, 0), msz))

	res := c.Constrain(geometry.Sz(w, h))
	s.SetBounds(geometry.FromPointSize(s.Position(), res))
	return res
}

func (s *respSplit) Draw(ctx widget.Context, cv widget.Canvas) {
	if !s.IsVisible() {
		return
	}
	b := s.Bounds()
	cv.PushClip(b)
	cv.PushTransform(b.Min)
	for _, ch := range []widget.Widget{s.side, s.div, s.main} {
		widget.StampScreenOrigin(ch, cv)
		widget.DrawChild(ch, ctx, cv)
	}
	cv.PopTransform()
	cv.PopClip()
}

func (s *respSplit) Event(ctx widget.Context, e event.Event) bool {
	if !s.IsVisible() || !s.IsEnabled() {
		return false
	}
	if me, ok := e.(*event.MouseEvent); ok {
		loc := *me
		loc.Position = me.Position.Sub(s.Bounds().Min)
		for _, ch := range []widget.Widget{s.main, s.side} {
			if getBounds(ch).Contains(loc.Position) && ch.Event(ctx, &loc) {
				return true
			}
		}
		return false
	}
	if we, ok := e.(*event.WheelEvent); ok {
		loc := *we
		loc.Position = we.Position.Sub(s.Bounds().Min)
		for _, ch := range []widget.Widget{s.main, s.side} {
			if getBounds(ch).Contains(loc.Position) && ch.Event(ctx, &loc) {
				return true
			}
		}
		return false
	}
	return s.main.Event(ctx, e) || s.side.Event(ctx, e)
}

func (s *respSplit) Children() []widget.Widget {
	return []widget.Widget{s.side, s.div, s.main}
}

type spacer struct {
	widget.WidgetBase
}

func hSpc() *flexW {
	s := &spacer{}
	s.SetSelf(s)
	s.SetVisible(true)
	return flex(s)
}

func (s *spacer) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	sz := c.Constrain(geometry.Sz(c.MaxWidth, 0))
	s.SetBounds(geometry.FromPointSize(s.Position(), sz))
	return sz
}

func (s *spacer) Draw(_ widget.Context, _ widget.Canvas)     {}
func (s *spacer) Event(_ widget.Context, _ event.Event) bool { return false }
func (s *spacer) Children() []widget.Widget                  { return nil }

type div struct {
	widget.WidgetBase
	col  widget.Color
	vert bool
}

func newDiv(c widget.Color, vert bool) *div {
	d := &div{col: c, vert: vert}
	d.SetSelf(d)
	d.SetVisible(true)
	return d
}

func newHDiv(c widget.Color) *div { return newDiv(c, false) }
func newVDiv(c widget.Color) *div { return newDiv(c, true) }

func (d *div) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	var sz geometry.Size
	if d.vert {
		h := c.MaxHeight
		if h == geometry.Infinity {
			h = 1
		}
		sz = c.Constrain(geometry.Sz(1, h))
	} else {
		w := c.MaxWidth
		if w == geometry.Infinity {
			w = 1
		}
		sz = c.Constrain(geometry.Sz(w, 1))
	}
	d.SetBounds(geometry.FromPointSize(d.Position(), sz))
	return sz
}

func (d *div) Draw(_ widget.Context, cv widget.Canvas) {
	if d.IsVisible() {
		cv.DrawRect(d.Bounds(), d.col)
	}
}

func (d *div) Event(_ widget.Context, _ event.Event) bool { return false }
func (d *div) Children() []widget.Widget                  { return nil }

type logoMark struct {
	widget.WidgetBase
	sz  float32
	acc widget.Color
	bg  widget.Color
}

func newLogo(sz float32, acc, bg widget.Color) *logoMark {
	l := &logoMark{sz: sz, acc: acc, bg: bg}
	l.SetSelf(l)
	l.SetVisible(true)
	return l
}

func (l *logoMark) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	sz := c.Constrain(geometry.Sz(l.sz, l.sz))
	l.SetBounds(geometry.FromPointSize(l.Position(), sz))
	return sz
}

func (l *logoMark) Draw(_ widget.Context, cv widget.Canvas) {
	b := l.Bounds()
	cv.DrawRoundRect(b, l.acc.WithAlpha(0.18), 6)
	cv.StrokeRoundRect(b, l.acc.WithAlpha(0.45), 6, 1)

	cx := (b.Min.X + b.Max.X) / 2
	cy := (b.Min.Y + b.Max.Y) / 2

	cv.StrokeArc(geometry.Pt(cx, cy-2.6), 3.4, math.Pi, math.Pi, l.acc, 1.7)
	cv.DrawLine(geometry.Pt(cx-3.4, cy-2.6), geometry.Pt(cx-3.4, cy-0.8), l.acc, 1.7)
	cv.DrawLine(geometry.Pt(cx+3.4, cy-2.6), geometry.Pt(cx+3.4, cy-0.8), l.acc, 1.7)
	body := geometry.NewRect(cx-5.2, cy-0.8, 10.4, 7.2)
	cv.DrawRoundRect(body, l.acc, 2)
	cv.DrawCircle(geometry.Pt(cx, cy+2.8), 1.3, l.bg)
}

func (l *logoMark) Event(_ widget.Context, _ event.Event) bool { return false }
func (l *logoMark) Children() []widget.Widget                  { return nil }

type keyIcon struct {
	widget.WidgetBase
	col widget.Color
}

func newKeyIcon(c widget.Color) *keyIcon {
	g := &keyIcon{col: c}
	g.SetSelf(g)
	g.SetVisible(true)
	return g
}

func (g *keyIcon) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	sz := c.Constrain(geometry.Sz(14, 14))
	g.SetBounds(geometry.FromPointSize(g.Position(), sz))
	return sz
}

func (g *keyIcon) Draw(_ widget.Context, cv widget.Canvas) {
	b := g.Bounds()
	cx := (b.Min.X + b.Max.X) / 2
	cy := (b.Min.Y + b.Max.Y) / 2
	cv.StrokeCircle(geometry.Pt(cx-3, cy), 2.7, g.col, 1.4)
	cv.DrawLine(geometry.Pt(cx-0.3, cy), geometry.Pt(cx+5.5, cy), g.col, 1.4)
	cv.DrawLine(geometry.Pt(cx+3.2, cy), geometry.Pt(cx+3.2, cy+2.4), g.col, 1.4)
	cv.DrawLine(geometry.Pt(cx+5.2, cy), geometry.Pt(cx+5.2, cy+1.8), g.col, 1.4)
}

func (g *keyIcon) Event(_ widget.Context, _ event.Event) bool { return false }
func (g *keyIcon) Children() []widget.Widget                  { return nil }

type projItem struct {
	widget.WidgetBase
	name    string
	kCnt    int
	sel     bool
	hov     bool
	p       pal
	onClick func()
}

func newProjItem(name string, kCnt int, sel bool, p pal, onClick func()) *projItem {
	it := &projItem{
		name:    name,
		kCnt:    kCnt,
		sel:     sel,
		p:       p,
		onClick: onClick,
	}
	it.SetSelf(it)
	it.SetVisible(true)
	it.SetEnabled(true)
	return it
}

func (it *projItem) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	w := c.MaxWidth
	if w == geometry.Infinity {
		w = 180
	}
	sz := c.Constrain(geometry.Sz(w, 34))
	it.SetBounds(geometry.FromPointSize(it.Position(), sz))
	return sz
}

func (it *projItem) Draw(_ widget.Context, cv widget.Canvas) {
	b := it.Bounds()
	switch {
	case it.sel:
		cv.DrawRoundRect(b, it.p.surfAct, 6)
		bar := geometry.NewRect(b.Min.X, b.Min.Y+7, 3, b.Height()-14)
		cv.DrawRoundRect(bar, it.p.acc, 1.5)
	case it.hov:
		cv.DrawRoundRect(b, it.p.surfHov, 6)
	}

	dot := it.p.txtDim
	if it.sel {
		dot = it.p.acc
	}
	cv.DrawCircle(geometry.Pt(b.Min.X+15, (b.Min.Y+b.Max.Y)/2), 3, dot)

	fg := it.p.txtSec
	if it.sel || it.hov {
		fg = it.p.txt
	}
	nr := geometry.NewRect(b.Min.X+26, b.Min.Y, max(0, b.Width()-60), b.Height())
	cv.PushClip(nr)
	cv.DrawText(it.name, nr, 13, fg, it.sel, widget.TextAlignLeft)
	cv.PopClip()

	cs := strconv.Itoa(it.kCnt)
	pW, pH := float32(22), float32(18)
	pr := geometry.NewRect(b.Max.X-pW-8, b.Min.Y+(b.Height()-pH)/2, pW, pH)
	pBg := it.p.bg.WithAlpha(0.55)
	cFg := it.p.txtDim
	if it.sel {
		pBg = it.p.accSoft
		cFg = it.p.acc
	}
	cv.DrawRoundRect(pr, pBg, 9)
	cv.DrawText(cs, pr, 10, cFg, it.sel, widget.TextAlignCenter)
}

func (it *projItem) Event(ctx widget.Context, e event.Event) bool {
	me, ok := e.(*event.MouseEvent)
	if !ok {
		return false
	}
	switch me.MouseType {
	case event.MouseEnter:
		if !it.hov {
			it.hov = true
			it.SetNeedsRedraw(true)
			ctx.InvalidateRect(it.ScreenBounds())
		}
		ctx.SetCursor(widget.CursorPointer)
		return true
	case event.MouseLeave:
		if it.hov {
			it.hov = false
			it.SetNeedsRedraw(true)
			ctx.InvalidateRect(it.ScreenBounds())
		}
		ctx.SetCursor(widget.CursorDefault)
		return true
	case event.MouseRelease:
		if me.Button == event.ButtonLeft && it.Bounds().Contains(me.Position) {
			if it.onClick != nil {
				it.onClick()
			}
			return true
		}
	}
	return false
}

func (it *projItem) Children() []widget.Widget { return nil }

type envTab struct {
	widget.WidgetBase
	lbl     string
	cnt     int
	sel     bool
	hov     bool
	p       pal
	onClick func()
}

func newEnvTab(lbl string, cnt int, sel bool, p pal, onClick func()) *envTab {
	t := &envTab{
		lbl:     lbl,
		cnt:     cnt,
		sel:     sel,
		p:       p,
		onClick: onClick,
	}
	t.SetSelf(t)
	t.SetVisible(true)
	t.SetEnabled(true)
	return t
}

func (t *envTab) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	w := float32(len(t.lbl))*7.6 + 44
	if w < 72 {
		w = 72
	}
	sz := c.Constrain(geometry.Sz(w, 42))
	t.SetBounds(geometry.FromPointSize(t.Position(), sz))
	return sz
}

func (t *envTab) Draw(_ widget.Context, cv widget.Canvas) {
	b := t.Bounds()
	if t.hov && !t.sel {
		cv.DrawRect(b, t.p.surfHov)
	}

	fg := t.p.txtSec
	if t.sel || t.hov {
		fg = t.p.txt
	}

	lw := cv.MeasureText(t.lbl, 13, t.sel)
	tw := lw + 6 + 18
	sx := b.Min.X + (b.Width()-tw)/2
	if sx < b.Min.X+8 {
		sx = b.Min.X + 8
	}

	cv.PushClip(b)
	tr := geometry.NewRect(sx, b.Min.Y, lw+4, b.Height())
	cv.DrawText(t.lbl, tr, 13, fg, t.sel, widget.TextAlignLeft)

	bW, bH := float32(18), float32(16)
	br := geometry.NewRect(sx+lw+6, b.Min.Y+(b.Height()-bH)/2, bW, bH)
	bBg := t.p.surfAct
	bFg := t.p.txtDim
	if t.sel {
		bBg = t.p.accSoft
		bFg = t.p.acc
	}
	cv.DrawRoundRect(br, bBg, 8)
	cv.DrawText(strconv.Itoa(t.cnt), br, 10, bFg, false, widget.TextAlignCenter)

	if t.sel {
		bar := geometry.NewRect(b.Min.X+6, b.Max.Y-2, b.Width()-12, 2)
		cv.DrawRect(bar, t.p.acc)
	}
	cv.PopClip()
}

func (t *envTab) Event(ctx widget.Context, e event.Event) bool {
	me, ok := e.(*event.MouseEvent)
	if !ok {
		return false
	}
	switch me.MouseType {
	case event.MouseEnter:
		if !t.hov {
			t.hov = true
			t.SetNeedsRedraw(true)
			ctx.InvalidateRect(t.ScreenBounds())
		}
		ctx.SetCursor(widget.CursorPointer)
		return true
	case event.MouseLeave:
		if t.hov {
			t.hov = false
			t.SetNeedsRedraw(true)
			ctx.InvalidateRect(t.ScreenBounds())
		}
		ctx.SetCursor(widget.CursorDefault)
		return true
	case event.MouseRelease:
		if me.Button == event.ButtonLeft && t.Bounds().Contains(me.Position) {
			if t.onClick != nil {
				t.onClick()
			}
			return true
		}
	}
	return false
}

func (t *envTab) Children() []widget.Widget { return nil }

type btnKind uint8

const (
	btnPri btnKind = iota
	btnNeu
	btnGst
	btnDng
)

type btn struct {
	widget.WidgetBase
	lbl     string
	kind    btnKind
	h       float32
	padX    float32
	fs      float32
	fillW   bool
	p       pal
	hov     bool
	prs     bool
	onClick func(ctx widget.Context)
}

func newBtn(lbl string, kind btnKind, p pal, onClick func(ctx widget.Context)) *btn {
	b := &btn{
		lbl:     lbl,
		kind:    kind,
		h:       28,
		padX:    12,
		fs:      12,
		p:       p,
		onClick: onClick,
	}
	b.SetSelf(b)
	b.SetVisible(true)
	b.SetEnabled(true)
	return b
}

func (b *btn) Height(h float32) *btn { b.h = h; return b }
func (b *btn) PadX(p float32) *btn   { b.padX = p; return b }
func (b *btn) Font(f float32) *btn   { b.fs = f; return b }
func (b *btn) Fill(v bool) *btn      { b.fillW = v; return b }

func (b *btn) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	w := float32(len(b.lbl))*b.fs*0.52 + b.padX*2
	if w < 52 {
		w = 52
	}
	if b.fillW && c.HasBoundedWidth() {
		w = c.MaxWidth
	}
	sz := c.Constrain(geometry.Sz(w, b.h))
	b.SetBounds(geometry.FromPointSize(b.Position(), sz))
	return sz
}

func (b *btn) Draw(_ widget.Context, cv widget.Canvas) {
	r := b.Bounds()
	const rad float32 = 5

	var bg, bdr, fg widget.Color
	switch b.kind {
	case btnPri:
		bg = b.p.acc
		if b.hov {
			bg = b.p.accHov
		}
		if b.prs {
			bg = b.p.acc.Lerp(widget.ColorBlack, 0.12)
		}
		fg = b.p.onAcc
	case btnNeu:
		bg = b.p.surfAct
		if b.hov {
			bg = b.p.btnHov
		}
		if b.prs {
			bg = b.p.btnPrs
		}
		bdr = b.p.bdrStr
		fg = b.p.txt
	case btnGst:
		if b.hov {
			bg = b.p.surfAct
		}
		if b.prs {
			bg = b.p.surfHov
		}
		fg = b.p.txtSec
		if b.hov {
			fg = b.p.txt
		}
	case btnDng:
		bdr = b.p.dngBdr
		fg = b.p.dng
		if b.hov {
			bg = b.p.dngSoft
			bdr = b.p.dng
		}
		if b.prs {
			bg = b.p.dng.WithAlpha(0.22)
		}
	}

	if !bg.IsTransparent() {
		cv.DrawRoundRect(r, bg, rad)
	}
	if !bdr.IsTransparent() {
		cv.StrokeRoundRect(r, bdr, rad, 1)
	}

	cv.PushClip(r)
	cv.DrawText(b.lbl, r, b.fs, fg, b.kind == btnPri, widget.TextAlignCenter)
	cv.PopClip()
}

func (b *btn) clearPrs(ctx widget.Context) {
	if !b.prs {
		return
	}
	b.prs = false
	b.SetNeedsRedraw(true)
	if ctx != nil {
		ctx.InvalidateRect(b.ScreenBounds())
	}
}

func (b *btn) Event(ctx widget.Context, e event.Event) bool {
	if !b.IsVisible() || !b.IsEnabled() {
		return false
	}
	me, ok := e.(*event.MouseEvent)
	if !ok {
		return false
	}
	in := b.Bounds().Contains(me.Position)
	switch me.MouseType {
	case event.MouseEnter:
		if !b.hov {
			b.hov = true
			b.SetNeedsRedraw(true)
			ctx.InvalidateRect(b.ScreenBounds())
		}
		ctx.SetCursor(widget.CursorPointer)
		return true
	case event.MouseLeave:
		if b.hov || b.prs {
			b.hov = false
			b.prs = false
			b.SetNeedsRedraw(true)
			ctx.InvalidateRect(b.ScreenBounds())
		}
		ctx.SetCursor(widget.CursorDefault)
		return true
	case event.MousePress:
		if me.Button == event.ButtonLeft && in {
			b.prs = true
			b.SetNeedsRedraw(true)
			return true
		}
	case event.MouseRelease:
		was := b.prs
		b.prs = false
		b.SetNeedsRedraw(true)
		if me.Button == event.ButtonLeft && in && was {
			if b.onClick != nil {
				b.onClick(ctx)
			}
			return true
		}
	}
	return false
}

func (b *btn) Children() []widget.Widget { return nil }

type pill struct {
	widget.WidgetBase
	lbl string
	fg  widget.Color
	bg  widget.Color
	bdr widget.Color
}

func newPill(lbl string, fg, bg, bdr widget.Color) *pill {
	p := &pill{lbl: lbl, fg: fg, bg: bg, bdr: bdr}
	p.SetSelf(p)
	p.SetVisible(true)
	return p
}

func (p *pill) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	w := float32(len(p.lbl))*6.0 + 16
	sz := c.Constrain(geometry.Sz(w, 20))
	p.SetBounds(geometry.FromPointSize(p.Position(), sz))
	return sz
}

func (p *pill) Draw(_ widget.Context, cv widget.Canvas) {
	b := p.Bounds()
	cv.DrawRoundRect(b, p.bg, 10)
	if !p.bdr.IsTransparent() {
		cv.StrokeRoundRect(b, p.bdr, 10, 1)
	}
	cv.PushClip(b)
	cv.DrawText(p.lbl, b, 10, p.fg, true, widget.TextAlignCenter)
	cv.PopClip()
}

func (p *pill) Event(_ widget.Context, _ event.Event) bool { return false }
func (p *pill) Children() []widget.Widget                  { return nil }

type keyRow struct {
	widget.WidgetBase
	row *cRow
	hov bool
	p   pal
}

func newKeyRow(row *cRow, p pal) *keyRow {
	kr := &keyRow{row: row, p: p}
	kr.SetSelf(kr)
	kr.SetVisible(true)
	kr.SetEnabled(true)
	setParent(row, kr)
	return kr
}

func (kr *keyRow) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	sz := widget.LayoutChild(kr.row, ctx, c)
	setBounds(kr.row, geometry.FromPointSize(geometry.Pt(0, 0), sz))
	kr.SetBounds(geometry.FromPointSize(kr.Position(), sz))
	return sz
}

func (kr *keyRow) Draw(ctx widget.Context, cv widget.Canvas) {
	b := kr.Bounds()
	if kr.hov {
		cv.DrawRect(b, kr.p.surfHov)
	}
	cv.PushTransform(b.Min)
	widget.StampScreenOrigin(kr.row, cv)
	widget.DrawChild(kr.row, ctx, cv)
	cv.PopTransform()
	cv.DrawRect(geometry.NewRect(b.Min.X, b.Max.Y-1, b.Width(), 1), kr.p.bdr.WithAlpha(0.75))
}

func (kr *keyRow) setHov(ctx widget.Context, hov bool) {
	if kr.hov == hov {
		return
	}
	kr.hov = hov
	kr.SetNeedsRedraw(true)
	if ctx != nil {
		ctx.InvalidateRect(kr.ScreenBounds())
	}
}

func (kr *keyRow) Event(ctx widget.Context, e event.Event) bool {
	if me, ok := e.(*event.MouseEvent); ok {
		loc := *me
		loc.Position = me.Position.Sub(kr.Bounds().Min)
		return kr.row.Event(ctx, &loc)
	}
	return kr.row.Event(ctx, e)
}

func (kr *keyRow) Children() []widget.Widget { return []widget.Widget{kr.row} }

type hovScope struct {
	wrap
	clip widget.Widget
	rows []*keyRow
	hov  *keyRow
}

func newHovScope(ch, clip widget.Widget) *hovScope {
	s := &hovScope{clip: clip}
	s.init(s, ch)
	return s
}

func (s *hovScope) SetRows(rows []*keyRow) {
	if s.hov != nil {
		s.hov.hov = false
		s.hov = nil
	}
	s.rows = rows
}

func (s *hovScope) update(ctx widget.Context, pos geometry.Point) {
	var tgt *keyRow
	inClip := s.clip == nil
	if !inClip {
		if b, ok := s.clip.(interface{ ScreenBounds() geometry.Rect }); ok {
			inClip = b.ScreenBounds().Contains(pos)
		}
	}
	if inClip {
		for _, r := range s.rows {
			if r.ScreenBounds().Contains(pos) {
				tgt = r
				break
			}
		}
	}
	if tgt == s.hov {
		return
	}
	if s.hov != nil {
		s.hov.setHov(ctx, false)
	}
	if tgt != nil {
		tgt.setHov(ctx, true)
	}
	s.hov = tgt
}

func (s *hovScope) clear(ctx widget.Context) {
	if s.hov == nil {
		return
	}
	s.hov.setHov(ctx, false)
	s.hov = nil
}

func clearAllPrs(ctx widget.Context, w widget.Widget) {
	if w == nil {
		return
	}
	if b, ok := w.(*btn); ok {
		b.clearPrs(ctx)
		return
	}
	for _, ch := range w.Children() {
		clearAllPrs(ctx, ch)
	}
}

func (s *hovScope) Event(ctx widget.Context, e event.Event) bool {
	if me, ok := e.(*event.MouseEvent); ok {
		switch me.MouseType {
		case event.MouseMove:
			s.update(ctx, me.Position)
		case event.MouseLeave:
			s.clear(ctx)
		}
		res := s.ch.Event(ctx, e)
		if me.MouseType == event.MouseRelease {
			clearAllPrs(ctx, s.ch)
		}
		return res
	}
	return s.ch.Event(ctx, e)
}

type dlgPainter struct {
	p   pal
	dng bool
}

func (dp dlgPainter) PaintDialog(cv widget.Canvas, ps dialog.PaintState) {
	if ps.Bounds.IsEmpty() {
		return
	}

	const rad float32 = 8
	cv.DrawRoundRect(ps.Bounds.Expand(4).TranslateXY(0, 6), widget.RGBA(0, 0, 0, 0.35), rad+4)
	cv.DrawRoundRect(ps.Bounds, dp.p.surf, rad)
	cv.StrokeRoundRect(ps.Bounds, dp.p.bdrStr, rad, 1)

	cv.DrawRect(geometry.NewRect(ps.Bounds.Min.X+1, ps.Bounds.Min.Y+51, ps.Bounds.Width()-2, 1), dp.p.bdr)

	if ps.Title != "" {
		tr := geometry.NewRect(ps.Bounds.Min.X+24, ps.Bounds.Min.Y+14, ps.Bounds.Width()-48, 26)
		cv.DrawText(ps.Title, tr, 15, dp.p.txt, true, widget.TextAlignLeft)
	}

	cv.DrawRect(geometry.NewRect(ps.Bounds.Min.X+1, ps.Bounds.Max.Y-60, ps.Bounds.Width()-2, 1), dp.p.bdr)

	for i, a := range ps.Actions {
		if i >= len(ps.ActionRects) {
			break
		}
		r := ps.ActionRects[i]
		switch a.Variant {
		case dialog.VariantFilled:
			bg := dp.p.acc
			if dp.dng {
				bg = dp.p.dng
			}
			cv.DrawRoundRect(r, bg, 5)
			cv.DrawText(a.Label, r, 12, widget.ColorWhite, true, widget.TextAlignCenter)
		case dialog.VariantOutlined:
			cv.DrawRoundRect(r, dp.p.surfAct, 5)
			cv.StrokeRoundRect(r, dp.p.bdrStr, 5, 1)
			cv.DrawText(a.Label, r, 12, dp.p.txt, false, widget.TextAlignCenter)
		default:
			cv.DrawText(a.Label, r, 12, dp.p.txtSec, false, widget.TextAlignCenter)
		}
	}
}

func (dp dlgPainter) DialogPadding() float32     { return 24 }
func (dp dlgPainter) DialogTitleHeight() float32 { return 52 }
func (dp dlgPainter) DialogMaxWidth() float32    { return 480 }

var (
	_ dialog.Painter       = dlgPainter{}
	_ dialog.LayoutMetrics = dlgPainter{}
)
