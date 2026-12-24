package main

import (
	"errors"
	"testing"

	"github.com/gogpu/gg"
	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/render"
	"github.com/gogpu/ui/theme/devtools"
	"github.com/gogpu/ui/widget"
)

func drawFrame(root widget.Widget, dt *devtools.Theme, w, h int) *gg.Context {
	ctx := widget.NewContext()
	ctx.SetThemeProvider(dt)
	ctx.SetWindowSize(geometry.Sz(float32(w), float32(h)))
	root.Layout(ctx, geometry.Tight(geometry.Sz(float32(w), float32(h))))
	dc := gg.NewContext(w, h)
	cv := render.NewCanvas(dc, w, h)
	cv.Clear(widget.Hex(0x1E1F22))
	widget.DrawTree(root, ctx, cv)
	return dc
}

func sendMove(root widget.Widget, ctx widget.Context, x, y float32) {
	pos := geometry.Pt(x, y)
	root.Event(ctx, event.NewMouseEvent(event.MouseMove, event.ButtonNone, 0, pos, pos, 0))
}

func hovCount(rows []*keyRow) int {
	n := 0
	for _, r := range rows {
		if r.hov {
			n++
		}
	}
	return n
}

type stubClip struct {
	txt string
	err error
}

func (c *stubClip) ClipboardRead() (string, error)   { return c.txt, c.err }
func (c *stubClip) ClipboardWrite(text string) error {
	if c.err != nil {
		return c.err
	}
	c.txt = text
	return nil
}

func TestHoverAndPress(t *testing.T) {
	const w, h = 980, 620
	dt := devtools.NewDarkTheme(devtools.WithAccentColor(widget.Hex(0x3B9B7E)))
	cb := &stubClip{}
	m := newMockup(dt, cb)
	root := m.buildRoot()

	ctx := widget.NewContext()
	ctx.SetThemeProvider(dt)
	ctx.SetWindowSize(geometry.Sz(w, h))
	drawFrame(root, dt, w, h)

	if len(m.hov.rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(m.hov.rows))
	}

	r0 := m.hov.rows[0].ScreenBounds()
	r1 := m.hov.rows[1].ScreenBounds()

	sendMove(root, ctx, r0.Min.X+40, (r0.Min.Y+r0.Max.Y)/2)
	if !m.hov.rows[0].hov || hovCount(m.hov.rows) != 1 {
		t.Fatalf("expected only row 0 hovered")
	}

	sendMove(root, ctx, r0.Max.X-100, (r0.Min.Y+r0.Max.Y)/2)
	if !m.hov.rows[0].hov || hovCount(m.hov.rows) != 1 {
		t.Fatalf("expected row 0 hovered over button")
	}

	sendMove(root, ctx, r1.Min.X+40, (r1.Min.Y+r1.Max.Y)/2)
	if !m.hov.rows[1].hov || hovCount(m.hov.rows) != 1 {
		t.Fatalf("expected only row 1 hovered")
	}

	sendMove(root, ctx, r1.Min.X+40, r1.Max.Y+200)
	if hovCount(m.hov.rows) != 0 {
		t.Fatalf("expected 0 rows hovered outside clip")
	}

	sendMove(root, ctx, r0.Min.X+40, (r0.Min.Y+r0.Max.Y)/2)
	root.Event(ctx, event.NewMouseEvent(event.MouseLeave, event.ButtonNone, 0, geometry.Point{}, geometry.Point{}, 0))
	if hovCount(m.hov.rows) != 0 {
		t.Fatalf("expected 0 rows hovered after MouseLeave")
	}

	winPos := geometry.Pt(600, 300)

	proj := m.projSlot.ch.(*primitives.BoxWidget).Children()[0].(*projItem)
	proj.Event(ctx, event.NewMouseEvent(event.MouseEnter, event.ButtonNone, 0, winPos, winPos, 0))
	if !proj.hov {
		t.Fatal("expected projItem hovered on MouseEnter with window-space coords")
	}
	proj.Event(ctx, event.NewMouseEvent(event.MouseLeave, event.ButtonNone, 0, winPos, winPos, 0))
	if proj.hov {
		t.Fatal("expected projItem hover cleared on MouseLeave")
	}

	tab := m.envSlot.ch.(*cRow).kids[0].(*envTab)
	tab.Event(ctx, event.NewMouseEvent(event.MouseEnter, event.ButtonNone, 0, winPos, winPos, 0))
	if !tab.hov {
		t.Fatal("expected envTab hovered on MouseEnter with window-space coords")
	}
	tab.Event(ctx, event.NewMouseEvent(event.MouseLeave, event.ButtonNone, 0, winPos, winPos, 0))
	if tab.hov {
		t.Fatal("expected envTab hover cleared on MouseLeave")
	}

	actBox := m.hov.rows[0].row.kids[3].(*primitives.BoxWidget)
	actKids := actBox.Children()[0].(*cRow).kids
	cpy := actKids[0].(*btn)
	upd := actKids[1].(*btn)

	cpyB := cpy.ScreenBounds()
	cpyPos := geometry.Pt((cpyB.Min.X+cpyB.Max.X)/2, (cpyB.Min.Y+cpyB.Max.Y)/2)
	root.Event(ctx, event.NewMouseEvent(event.MousePress, event.ButtonLeft, 1, cpyPos, cpyPos, 0))
	root.Event(ctx, event.NewMouseEvent(event.MouseRelease, event.ButtonLeft, 0, cpyPos, cpyPos, 0))
	wantURI := "hush://coderride/prod/DB_URL"
	if cb.txt != wantURI {
		t.Fatalf("expected clipboard %q, got %q", wantURI, cb.txt)
	}
	if m.status.Get() != "Copied "+wantURI+" to clipboard" {
		t.Fatalf("unexpected status: %q", m.status.Get())
	}

	cb.err = errors.New("no display")
	root.Event(ctx, event.NewMouseEvent(event.MousePress, event.ButtonLeft, 1, cpyPos, cpyPos, 0))
	root.Event(ctx, event.NewMouseEvent(event.MouseRelease, event.ButtonLeft, 0, cpyPos, cpyPos, 0))
	if m.status.Get() != "Copy failed: no display" {
		t.Fatalf("unexpected error status: %q", m.status.Get())
	}
	cb.err = nil

	upd.Event(ctx, event.NewMouseEvent(event.MouseEnter, event.ButtonNone, 0, winPos, winPos, 0))
	if !upd.hov {
		t.Fatal("expected btn hovered on MouseEnter with window-space coords")
	}
	upd.Event(ctx, event.NewMouseEvent(event.MouseLeave, event.ButtonNone, 0, winPos, winPos, 0))
	if upd.hov {
		t.Fatal("expected btn hover cleared on MouseLeave")
	}

	ub := upd.ScreenBounds()
	upPos := geometry.Pt((ub.Min.X+ub.Max.X)/2, (ub.Min.Y+ub.Max.Y)/2)
	root.Event(ctx, event.NewMouseEvent(event.MousePress, event.ButtonLeft, 1, upPos, upPos, 0))
	if !upd.prs {
		t.Fatal("expected btn pressed on MousePress")
	}
	outPos := geometry.Pt(10, 10)
	root.Event(ctx, event.NewMouseEvent(event.MouseRelease, event.ButtonLeft, 0, outPos, outPos, 0))
	if upd.prs {
		t.Fatal("expected btn pressed cleared after releasing outside")
	}

	m.scrollY.Set(120)
	m.envIdx = 0
	m.syncKeys()
	if m.scrollY.Get() != 0 {
		t.Fatalf("expected scrollY reset to 0, got %v", m.scrollY.Get())
	}
	if m.hov.hov != nil || len(m.hov.rows) != 4 {
		t.Fatalf("expected cleared hover and 4 rows after env switch")
	}
}
