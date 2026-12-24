package main

import (
	"strconv"
	"strings"

	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/widget"
)

type textPos struct {
	line int
	col  int
}

func posLess(a, b textPos) bool {
	if a.line != b.line {
		return a.line < b.line
	}
	return a.col < b.col
}

type codeEditor struct {
	widget.WidgetBase
	p        pal
	clip     widget.ClipboardProvider
	lines    [][]rune
	parsed   hvParseResult
	cur      textPos
	anchor   textPos
	hasSel   bool
	dragging bool
	scrollY  float32
	lineH    float32
	fs       float32
	padY     float32
	padX     float32
	gutterW  float32
	onChange func(text string, parsed hvParseResult)

	// Cached from Draw for click/drag hit-testing.
	glyphX [][]float32
}

func newCodeEditor(initial string, p pal, clip widget.ClipboardProvider, onChange func(text string, parsed hvParseResult)) *codeEditor {
	ed := &codeEditor{
		p:        p,
		clip:     clip,
		lineH:    21,
		fs:       12.5,
		padY:     10,
		padX:     12,
		gutterW:  38,
		onChange: onChange,
	}
	ed.SetSelf(ed)
	ed.SetVisible(true)
	ed.SetEnabled(true)
	ed.setText(initial)
	return ed
}

func (e *codeEditor) IsFocusable() bool {
	return e.IsEnabled() && e.IsVisible()
}

func (e *codeEditor) Text() string {
	var b strings.Builder
	for i, l := range e.lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(string(l))
	}
	return b.String()
}

func (e *codeEditor) Parsed() hvParseResult {
	return e.parsed
}

func (e *codeEditor) setText(s string) {
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	raw := strings.Split(norm, "\n")
	e.lines = make([][]rune, len(raw))
	for i, l := range raw {
		e.lines[i] = []rune(l)
	}
	e.cur = textPos{line: len(e.lines) - 1, col: len(e.lines[len(e.lines)-1])}
	e.hasSel = false
	e.reparse()
}

func (e *codeEditor) reparse() {
	e.parsed = parseHVApply(e.Text())
	if e.onChange != nil {
		e.onChange(e.Text(), e.parsed)
	}
}

func (e *codeEditor) orderedSel() (textPos, textPos) {
	if posLess(e.anchor, e.cur) {
		return e.anchor, e.cur
	}
	return e.cur, e.anchor
}

func (e *codeEditor) setCursor(pos textPos, keepSel bool) {
	pos.line = max(0, min(pos.line, len(e.lines)-1))
	pos.col = max(0, min(pos.col, len(e.lines[pos.line])))
	if keepSel {
		if !e.hasSel {
			e.anchor = e.cur
			e.hasSel = true
		}
		if pos == e.anchor {
			e.hasSel = false
		}
	} else {
		e.hasSel = false
		e.anchor = pos
	}
	e.cur = pos
	e.ensureVisible()
}

func (e *codeEditor) ensureVisible() {
	h := e.Bounds().Height()
	if h <= 0 {
		return
	}
	viewH := h - e.padY*2
	top := float32(e.cur.line) * e.lineH
	bot := top + e.lineH
	if top < e.scrollY {
		e.scrollY = top
	} else if bot > e.scrollY+viewH {
		e.scrollY = bot - viewH
	}
	e.clampScroll()
}

func (e *codeEditor) clampScroll() {
	h := e.Bounds().Height()
	if h <= 0 {
		return
	}
	contentH := float32(len(e.lines)) * e.lineH
	maxScroll := max(0, contentH-(h-e.padY*2))
	e.scrollY = max(0, min(e.scrollY, maxScroll))
}

func (e *codeEditor) selectedText() string {
	if !e.hasSel {
		return ""
	}
	a, b := e.orderedSel()
	if a.line == b.line {
		return string(e.lines[a.line][a.col:b.col])
	}
	var sb strings.Builder
	sb.WriteString(string(e.lines[a.line][a.col:]))
	for i := a.line + 1; i < b.line; i++ {
		sb.WriteByte('\n')
		sb.WriteString(string(e.lines[i]))
	}
	sb.WriteByte('\n')
	sb.WriteString(string(e.lines[b.line][:b.col]))
	return sb.String()
}

func (e *codeEditor) deleteSelection() bool {
	if !e.hasSel {
		return false
	}
	a, b := e.orderedSel()
	if a.line == b.line {
		line := e.lines[a.line]
		out := make([]rune, 0, len(line)-(b.col-a.col))
		out = append(out, line[:a.col]...)
		out = append(out, line[b.col:]...)
		e.lines[a.line] = out
	} else {
		head := e.lines[a.line][:a.col]
		tail := e.lines[b.line][b.col:]
		merged := make([]rune, 0, len(head)+len(tail))
		merged = append(merged, head...)
		merged = append(merged, tail...)
		e.lines[a.line] = merged
		e.lines = append(e.lines[:a.line+1], e.lines[b.line+1:]...)
	}
	e.cur = a
	e.anchor = a
	e.hasSel = false
	return true
}

func (e *codeEditor) insertText(s string) {
	if e.hasSel {
		e.deleteSelection()
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if s == "" {
		return
	}
	parts := strings.Split(s, "\n")
	curLine := e.lines[e.cur.line]
	before := curLine[:e.cur.col]
	after := curLine[e.cur.col:]

	if len(parts) == 1 {
		ins := []rune(parts[0])
		merged := make([]rune, 0, len(curLine)+len(ins))
		merged = append(merged, before...)
		merged = append(merged, ins...)
		merged = append(merged, after...)
		e.lines[e.cur.line] = merged
		e.cur.col += len(ins)
		e.anchor = e.cur
		return
	}

	first := make([]rune, 0, len(before)+len([]rune(parts[0])))
	first = append(first, before...)
	first = append(first, []rune(parts[0])...)

	lastRunes := []rune(parts[len(parts)-1])
	last := make([]rune, 0, len(lastRunes)+len(after))
	last = append(last, lastRunes...)
	last = append(last, after...)

	newLines := make([][]rune, 0, len(e.lines)+len(parts)-1)
	newLines = append(newLines, e.lines[:e.cur.line]...)
	newLines = append(newLines, first)
	for i := 1; i < len(parts)-1; i++ {
		newLines = append(newLines, []rune(parts[i]))
	}
	newLines = append(newLines, last)
	newLines = append(newLines, e.lines[e.cur.line+1:]...)
	e.lines = newLines
	e.cur = textPos{line: e.cur.line + len(parts) - 1, col: len(lastRunes)}
	e.anchor = e.cur
}

func (e *codeEditor) changed(ctx widget.Context) {
	e.ensureVisible()
	e.reparse()
	e.SetNeedsRedraw(true)
	ctx.InvalidateRect(e.ScreenBounds())
}

func (e *codeEditor) tokColor(k tokKind) (widget.Color, bool) {
	switch k {
	case tokAdd:
		return e.p.acc, true
	case tokUpdate:
		return e.p.warn, true
	case tokSet:
		return widget.Hex(0x6BA4F5), true
	case tokDelete:
		return e.p.dng, true
	case tokKey:
		return widget.Hex(0x7CC4D8), false
	case tokValue:
		return widget.Hex(0x98C379), false
	case tokIgnored:
		return e.p.txtDim, false
	case tokError:
		return e.p.dng, false
	default:
		return e.p.txt, false
	}
}

func (e *codeEditor) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	w := c.MaxWidth
	if w == geometry.Infinity {
		w = 540
	}
	h := float32(190)
	if ctx != nil {
		if wh := ctx.WindowSize().Height; wh > 0 {
			h = max(84, min(196, wh*0.30))
		}
	}
	if c.HasBoundedHeight() && c.MaxHeight < h {
		h = c.MaxHeight
	}
	sz := c.Constrain(geometry.Sz(w, h))
	e.SetBounds(geometry.FromPointSize(e.Position(), sz))
	e.clampScroll()
	return sz
}

func (e *codeEditor) Draw(_ widget.Context, cv widget.Canvas) {
	if !e.IsVisible() {
		return
	}
	b := e.Bounds()
	const rad float32 = 6

	cv.DrawRoundRect(b, e.p.inBg, rad)
	bdrCol := e.p.bdrStr
	if e.IsFocused() {
		bdrCol = e.p.acc
	}
	cv.StrokeRoundRect(b, bdrCol, rad, 1)

	gutterRect := geometry.NewRect(b.Min.X+1, b.Min.Y+1, e.gutterW-1, b.Height()-2)
	cv.DrawRoundRect(gutterRect, e.p.surf, rad-1)
	cv.DrawRect(geometry.NewRect(b.Min.X+e.gutterW-rad, b.Min.Y+1, rad, b.Height()-2), e.p.surf)
	cv.DrawRect(geometry.NewRect(b.Min.X+e.gutterW, b.Min.Y+1, 1, b.Height()-2), e.p.bdr)

	cv.PushClip(geometry.NewRect(b.Min.X+1, b.Min.Y+1, b.Width()-2, b.Height()-2))

	textX := b.Min.X + e.gutterW + e.padX
	textW := b.Max.X - textX - 10

	if cap(e.glyphX) < len(e.lines) {
		e.glyphX = make([][]float32, len(e.lines))
	} else {
		e.glyphX = e.glyphX[:len(e.lines)]
	}

	selA, selB := e.orderedSel()

	for i, runes := range e.lines {
		y := b.Min.Y + e.padY + float32(i)*e.lineH - e.scrollY
		if y+e.lineH < b.Min.Y || y > b.Max.Y {
			e.glyphX[i] = nil
			continue
		}

		hasErr := i < len(e.parsed.Lines) && e.parsed.Lines[i].Err != ""
		if hasErr {
			cv.DrawRect(geometry.NewRect(b.Min.X+e.gutterW+1, y, b.Width()-e.gutterW-2, e.lineH), e.p.dng.WithAlpha(0.11))
			cv.DrawRect(geometry.NewRect(b.Min.X+e.gutterW+1, y, 2, e.lineH), e.p.dng)
		} else if e.IsFocused() && i == e.cur.line {
			cv.DrawRect(geometry.NewRect(b.Min.X+e.gutterW+1, y, b.Width()-e.gutterW-2, e.lineH), e.p.surfAct.WithAlpha(0.55))
		}

		numCol := e.p.txtDim
		if hasErr {
			numCol = e.p.dng
		} else if e.IsFocused() && i == e.cur.line {
			numCol = e.p.txtSec
		}
		numRect := geometry.NewRect(b.Min.X+2, y, e.gutterW-10, e.lineH)
		cv.DrawText(strconv.Itoa(i+1), numRect, 11, numCol, false, widget.TextAlignRight)

		offsets := make([]float32, len(runes)+1)
		var toks []hvTok
		if i < len(e.parsed.Lines) {
			toks = e.parsed.Lines[i].Tokens
		}
		if len(toks) == 0 && len(runes) > 0 {
			toks = []hvTok{{kind: tokSpace, text: string(runes)}}
		}

		xOff := float32(0)
		runeIdx := 0
		for _, tok := range toks {
			_, bold := e.tokColor(tok.kind)
			tr := []rune(tok.text)
			tokBase := xOff
			for j := range tr {
				if runeIdx < len(runes) {
					offsets[runeIdx] = xOff
					xOff = tokBase + cv.MeasureText(string(tr[:j+1]), e.fs, bold)
					runeIdx++
				}
			}
		}
		offsets[len(runes)] = xOff
		e.glyphX[i] = offsets

		if e.hasSel && i >= selA.line && i <= selB.line {
			sc := 0
			ec := len(runes)
			if i == selA.line {
				sc = selA.col
			}
			if i == selB.line {
				ec = selB.col
			}
			sx := textX + offsets[sc]
			ex := textX + offsets[ec]
			if i < selB.line && ec == len(runes) {
				ex += 5
			}
			if ex > sx {
				cv.DrawRect(geometry.NewRect(sx, y+1, ex-sx, e.lineH-2), e.p.acc.WithAlpha(0.28))
			}
		}

		rPos := 0
		for _, tok := range toks {
			col, bold := e.tokColor(tok.kind)
			tLen := len([]rune(tok.text))
			tx := textX + offsets[rPos]
			if tok.kind != tokSpace {
				tr := geometry.NewRect(tx, y, textW, e.lineH)
				cv.DrawText(tok.text, tr, e.fs, col, bold, widget.TextAlignLeft)
			}
			if tok.kind == tokError {
				ex := textX + offsets[min(rPos+tLen, len(runes))]
				if ex > tx {
					cv.DrawLine(geometry.Pt(tx, y+e.lineH-3), geometry.Pt(ex, y+e.lineH-3), e.p.dng, 1.2)
				}
			}
			rPos += tLen
		}

		if e.IsFocused() && i == e.cur.line {
			cCol := min(e.cur.col, len(offsets)-1)
			cx := textX + offsets[cCol]
			cv.DrawRect(geometry.NewRect(cx, y+2, 1.5, e.lineH-4), e.p.acc)
		}
	}

	contentH := float32(len(e.lines)) * e.lineH
	viewH := b.Height() - e.padY*2
	if contentH > viewH && viewH > 0 {
		trackH := b.Height() - 8
		thumbH := max(24, trackH*(viewH/contentH))
		maxScroll := contentH - viewH
		ratio := float32(0)
		if maxScroll > 0 {
			ratio = e.scrollY / maxScroll
		}
		ty := b.Min.Y + 4 + ratio*(trackH-thumbH)
		cv.DrawRoundRect(geometry.NewRect(b.Max.X-6, ty, 3.5, thumbH), e.p.bdrStr.WithAlpha(0.8), 2)
	}

	cv.PopClip()
}

func (e *codeEditor) hitTest(pos geometry.Point) textPos {
	b := e.Bounds()
	line := int((pos.Y - b.Min.Y - e.padY + e.scrollY) / e.lineH)
	line = max(0, min(line, len(e.lines)-1))

	relX := pos.X - (b.Min.X + e.gutterW + e.padX)
	if relX <= 0 {
		return textPos{line: line, col: 0}
	}

	if line < len(e.glyphX) && len(e.glyphX[line]) == len(e.lines[line])+1 {
		offs := e.glyphX[line]
		for c := 0; c < len(e.lines[line]); c++ {
			mid := (offs[c] + offs[c+1]) / 2
			if relX < mid {
				return textPos{line: line, col: c}
			}
		}
		return textPos{line: line, col: len(e.lines[line])}
	}

	est := int(relX/(e.fs*0.56) + 0.5)
	est = max(0, min(est, len(e.lines[line])))
	return textPos{line: line, col: est}
}

func (e *codeEditor) Event(ctx widget.Context, ev event.Event) bool {
	if !e.IsVisible() || !e.IsEnabled() {
		return false
	}
	switch v := ev.(type) {
	case *event.MouseEvent:
		return e.handleMouse(ctx, v)
	case *event.WheelEvent:
		e.scrollY -= v.Delta.Y * e.lineH * 2
		e.clampScroll()
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case *event.KeyEvent:
		return e.handleKey(ctx, v)
	}
	return false
}

func (e *codeEditor) handleMouse(ctx widget.Context, me *event.MouseEvent) bool {
	in := e.Bounds().Contains(me.Position)
	switch me.MouseType {
	case event.MouseEnter:
		ctx.SetCursor(widget.CursorText)
		return true
	case event.MouseLeave:
		ctx.SetCursor(widget.CursorDefault)
		return true
	case event.MousePress:
		if me.Button != event.ButtonLeft || !in {
			return false
		}
		ctx.RequestFocus(e)
		pos := e.hitTest(me.Position)
		e.setCursor(pos, me.Modifiers().IsShift())
		e.dragging = true
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case event.MouseMove:
		if in {
			ctx.SetCursor(widget.CursorText)
		}
		if e.dragging {
			pos := e.hitTest(me.Position)
			e.setCursor(pos, true)
			e.SetNeedsRedraw(true)
			ctx.InvalidateRect(e.ScreenBounds())
			return true
		}
	case event.MouseRelease:
		if e.dragging {
			e.dragging = false
			return true
		}
	}
	return false
}

func (e *codeEditor) handleKey(ctx widget.Context, ke *event.KeyEvent) bool {
	if !e.IsFocused() || ke.KeyType == event.KeyRelease {
		return false
	}
	ctrl := ke.Modifiers().IsCtrl() || ke.Modifiers().IsSuper()
	shift := ke.Modifiers().IsShift()

	switch {
	case ctrl && ke.Key == event.KeyA:
		e.anchor = textPos{line: 0, col: 0}
		last := len(e.lines) - 1
		e.cur = textPos{line: last, col: len(e.lines[last])}
		e.hasSel = e.anchor != e.cur
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case ctrl && ke.Key == event.KeyC:
		if e.hasSel && e.clip != nil {
			_ = e.clip.ClipboardWrite(e.selectedText())
		}
		return true
	case ctrl && ke.Key == event.KeyX:
		if e.hasSel {
			if e.clip != nil {
				_ = e.clip.ClipboardWrite(e.selectedText())
			}
			e.deleteSelection()
			e.changed(ctx)
		}
		return true
	case ctrl && ke.Key == event.KeyV:
		if e.clip != nil {
			if txt, err := e.clip.ClipboardRead(); err == nil && txt != "" {
				e.insertText(txt)
				e.changed(ctx)
			}
		}
		return true
	case ke.Key == event.KeyLeft:
		if !shift && e.hasSel {
			a, _ := e.orderedSel()
			e.setCursor(a, false)
		} else if e.cur.col > 0 {
			e.setCursor(textPos{line: e.cur.line, col: e.cur.col - 1}, shift)
		} else if e.cur.line > 0 {
			pl := e.cur.line - 1
			e.setCursor(textPos{line: pl, col: len(e.lines[pl])}, shift)
		}
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case ke.Key == event.KeyRight:
		if !shift && e.hasSel {
			_, b := e.orderedSel()
			e.setCursor(b, false)
		} else if e.cur.col < len(e.lines[e.cur.line]) {
			e.setCursor(textPos{line: e.cur.line, col: e.cur.col + 1}, shift)
		} else if e.cur.line < len(e.lines)-1 {
			e.setCursor(textPos{line: e.cur.line + 1, col: 0}, shift)
		}
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case ke.Key == event.KeyUp:
		if e.cur.line > 0 {
			e.setCursor(textPos{line: e.cur.line - 1, col: e.cur.col}, shift)
		} else {
			e.setCursor(textPos{line: 0, col: 0}, shift)
		}
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case ke.Key == event.KeyDown:
		if e.cur.line < len(e.lines)-1 {
			e.setCursor(textPos{line: e.cur.line + 1, col: e.cur.col}, shift)
		} else {
			last := len(e.lines) - 1
			e.setCursor(textPos{line: last, col: len(e.lines[last])}, shift)
		}
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case ke.Key == event.KeyHome:
		e.setCursor(textPos{line: e.cur.line, col: 0}, shift)
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case ke.Key == event.KeyEnd:
		e.setCursor(textPos{line: e.cur.line, col: len(e.lines[e.cur.line])}, shift)
		e.SetNeedsRedraw(true)
		ctx.InvalidateRect(e.ScreenBounds())
		return true
	case ke.Key == event.KeyBackspace:
		if e.deleteSelection() {
			e.changed(ctx)
			return true
		}
		if e.cur.col > 0 {
			l := e.lines[e.cur.line]
			out := make([]rune, 0, len(l)-1)
			out = append(out, l[:e.cur.col-1]...)
			out = append(out, l[e.cur.col:]...)
			e.lines[e.cur.line] = out
			e.cur.col--
			e.anchor = e.cur
			e.changed(ctx)
		} else if e.cur.line > 0 {
			pl := e.cur.line - 1
			prevLen := len(e.lines[pl])
			merged := make([]rune, 0, prevLen+len(e.lines[e.cur.line]))
			merged = append(merged, e.lines[pl]...)
			merged = append(merged, e.lines[e.cur.line]...)
			e.lines[pl] = merged
			e.lines = append(e.lines[:e.cur.line], e.lines[e.cur.line+1:]...)
			e.cur = textPos{line: pl, col: prevLen}
			e.anchor = e.cur
			e.changed(ctx)
		}
		return true
	case ke.Key == event.KeyDelete:
		if e.deleteSelection() {
			e.changed(ctx)
			return true
		}
		l := e.lines[e.cur.line]
		if e.cur.col < len(l) {
			out := make([]rune, 0, len(l)-1)
			out = append(out, l[:e.cur.col]...)
			out = append(out, l[e.cur.col+1:]...)
			e.lines[e.cur.line] = out
			e.changed(ctx)
		} else if e.cur.line < len(e.lines)-1 {
			merged := make([]rune, 0, len(l)+len(e.lines[e.cur.line+1]))
			merged = append(merged, l...)
			merged = append(merged, e.lines[e.cur.line+1]...)
			e.lines[e.cur.line] = merged
			e.lines = append(e.lines[:e.cur.line+1], e.lines[e.cur.line+2:]...)
			e.changed(ctx)
		}
		return true
	case ke.Key == event.KeyEnter, ke.Key == event.KeyNumpadEnter:
		e.insertText("\n")
		e.changed(ctx)
		return true
	case ke.Key == event.KeyTab:
		return false
	case ke.Key == event.KeySpace:
		e.insertText(" ")
		e.changed(ctx)
		return true
	default:
		if ctrl {
			return false
		}
		if ke.HasRune() && ke.Rune >= ' ' {
			e.insertText(string(ke.Rune))
			e.changed(ctx)
			return true
		}
	}
	return false
}

func (e *codeEditor) Children() []widget.Widget { return nil }
