package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
)

var (
	accent  = lipgloss.Color("#3B9B7E")
	txt     = lipgloss.Color("#E4E6EB")
	txtSec  = lipgloss.Color("#A0A6B1")
	txtDim  = lipgloss.Color("#6B7280")
	bdrCol  = lipgloss.Color("#343841")
	selBg   = lipgloss.Color("#23272F")
	dngCol  = lipgloss.Color("#E06C75")
	warnCol = lipgloss.Color("#D8A657")

	borderStyle     = lipgloss.NewStyle().Foreground(bdrCol)
	titleStyle      = lipgloss.NewStyle().Bold(true).Foreground(txt)
	accentStyle     = lipgloss.NewStyle().Bold(true).Foreground(accent)
	secStyle        = lipgloss.NewStyle().Foreground(txtSec)
	dimStyle        = lipgloss.NewStyle().Foreground(txtDim)
	errStyle        = lipgloss.NewStyle().Foreground(dngCol)
	warnStyle       = lipgloss.NewStyle().Bold(true).Foreground(warnCol)
	selRowStyle     = lipgloss.NewStyle().Bold(true).Foreground(txt)
	activeTabBorder = lipgloss.Border{
		Top:         "─",
		Bottom:      " ",
		Left:        "│",
		Right:       "│",
		TopLeft:     "╭",
		TopRight:    "╮",
		BottomLeft:  "┘",
		BottomRight: "└",
	}
	idleTabBorder = lipgloss.Border{
		Top:         "─",
		Bottom:      "─",
		Left:        "│",
		Right:       "│",
		TopLeft:     "╭",
		TopRight:    "╮",
		BottomLeft:  "┴",
		BottomRight: "┴",
	}
	tabActStyle = lipgloss.NewStyle().
			Border(activeTabBorder, true).
			BorderForeground(accent).
			Bold(true).
			Foreground(txt).
			Padding(0, 1)
	tabIdleStyle = lipgloss.NewStyle().
			Border(idleTabBorder, true).
			BorderForeground(bdrCol).
			Foreground(txtSec).
			Padding(0, 1)
	tabGapStyle = lipgloss.NewStyle().
			Border(lipgloss.Border{Bottom: "─"}, false, false, true, false).
			BorderForeground(bdrCol)
	boxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(bdrCol).Padding(1, 2)
	recBoxStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(warnCol).Padding(1, 2)
)

func (m model) View() string {
	innerW := m.width - 4
	var footerLines []string
	if m.status != "" {
		st := secStyle
		if m.statusErr {
			st = errStyle
		}
		if innerW > 0 {
			st = st.Width(innerW)
		}
		footerLines = append(footerLines, st.Render(m.status))
	}
	hintStyle := dimStyle
	if innerW > 0 {
		hintStyle = hintStyle.Width(innerW)
	}
	footerLines = append(footerLines, hintStyle.Render(m.viewHints()))
	footer := strings.Join(footerLines, "\n")

	footerH := lipgloss.Height(footer)
	bodyH := 0
	if m.height > 2 && innerW > 0 {
		bodyH = max(1, m.height-2-footerH-1)
	}

	var body string
	modal := false
	switch m.screen {
	case screenProjects:
		body = m.viewProjects(bodyH)
	case screenVault:
		body = m.viewVault(bodyH)
	case screenForm:
		body = m.viewForm()
		modal = true
	case screenConfirm:
		body = m.viewConfirm()
		modal = true
	case screenRecovery:
		body = m.viewRecovery()
		modal = true
	case screenFileTree:
		body = m.viewFileTree()
	case screenApplyEditor:
		body = m.viewApplyEditor()
	}
	body = strings.TrimRight(body, "\n")

	var content string
	if m.height > 2 && innerW > 0 {
		innerH := m.height - 2
		if modal && bodyH > lipgloss.Height(body) {
			body = lipgloss.Place(innerW, bodyH, lipgloss.Center, lipgloss.Center, body)
		}
		gap := max(2, innerH-lipgloss.Height(body)-footerH+1)
		content = body + strings.Repeat("\n", gap) + footer
	} else {
		content = body + "\n\n" + footer
	}

	frame := lipgloss.NewStyle().Padding(1, 2)
	if m.width > 0 && m.height > 0 {
		frame = frame.Width(m.width).Height(m.height)
	}
	return frame.Render(content)
}

func (m model) viewHeader(subtitle, right string) string {
	left := accentStyle.Render("HushRing")
	if subtitle != "" {
		left += "  " + secStyle.Render(subtitle)
	}
	w := m.width - 4
	if w <= 0 {
		w = max(40, lipgloss.Width(left)+lipgloss.Width(right)+4)
	}
	line := left
	if right != "" {
		r := dimStyle.Render(right)
		if gap := w - lipgloss.Width(left) - lipgloss.Width(r); gap >= 2 {
			line = left + strings.Repeat(" ", gap) + r
		}
	}
	rule := borderStyle.Render(strings.Repeat("─", max(20, w)))
	return line + "\n" + rule + "\n\n"
}

func (m model) viewProjects(bodyH int) string {
	var b strings.Builder
	right := fmt.Sprintf("%d projects", len(m.projects))
	if len(m.projects) == 1 {
		right = "1 project"
	}
	b.WriteString(m.viewHeader("projects", right))

	if len(m.projects) == 0 {
		b.WriteString(secStyle.Render("No projects yet. Press n to create one or i to import a .bak file."))
		b.WriteString("\n")
		return b.String()
	}

	maxRows := visibleListRows(bodyH, 3, len(m.projects))
	start, end := listWindow(m.projIdx, len(m.projects), maxRows)
	if start > 0 {
		b.WriteString(dimStyle.Render(fmt.Sprintf("  ↑ %d more", start)))
		b.WriteString("\n")
	}
	for i := start; i < end; i++ {
		p := m.projects[i]
		if i == m.projIdx {
			b.WriteString(accentStyle.Render("▌ "))
			b.WriteString(selRowStyle.Render(p))
		} else {
			b.WriteString("  ")
			b.WriteString(secStyle.Render(p))
		}
		b.WriteString("\n")
	}
	if end < len(m.projects) {
		b.WriteString(dimStyle.Render(fmt.Sprintf("  ↓ %d more", len(m.projects)-end)))
		b.WriteString("\n")
	}
	return b.String()
}

func (m model) viewVault(bodyH int) string {
	var b strings.Builder
	right := "empty"
	if env := m.currentEnv(); env != "" {
		unit := "keys"
		if len(m.keys) == 1 {
			unit = "key"
		}
		right = fmt.Sprintf("%s · %d %s", env, len(m.keys), unit)
	}
	b.WriteString(m.viewHeader(m.proj+".db", right))

	if len(m.envs) == 0 {
		b.WriteString(dimStyle.Render("No environments yet. Press a to add a key or i to import a .env file."))
		b.WriteString("\n\n")
		return b.String()
	}
	tabMaxW := 0
	if m.width > 0 {
		tabMaxW = max(20, m.width-4)
	}
	b.WriteString(m.viewEnvTabs(tabMaxW))
	b.WriteString("\n\n")

	env := m.currentEnv()
	showCreated := m.width == 0 || m.width >= 96
	showRef := m.width == 0 || m.width >= 76
	showUpdated := m.width == 0 || m.width >= 50
	headers := []string{"KEY"}
	if showCreated {
		headers = append(headers, "CREATED")
	}
	if showUpdated {
		headers = append(headers, "UPDATED")
	}
	refCol := -1
	if showRef {
		refCol = len(headers)
		headers = append(headers, "REFERENCE")
	}

	maxRows := visibleListRows(bodyH, 13, len(m.keys))
	start, end := listWindow(m.keyIdx, len(m.keys), maxRows)
	if start > 0 {
		b.WriteString(dimStyle.Render(fmt.Sprintf("  ↑ %d more", start)))
		b.WriteString("\n")
	}

	selRow := m.keyIdx - start
	rows := make([][]string, 0, end-start)
	for i := start; i < end; i++ {
		k := m.keys[i]
		name := "  " + k.Key
		if i == m.keyIdx {
			name = accentStyle.Background(selBg).Render("▌") +
				lipgloss.NewStyle().Background(selBg).Render(" ") +
				selRowStyle.Background(selBg).Render(k.Key)
		}
		row := []string{name}
		if showCreated {
			row = append(row, time.Unix(k.CreatedAt, 0).Format("02-Jan-2006 15:04"))
		}
		if showUpdated {
			row = append(row, time.Unix(k.UpdatedAt, 0).Format("02-Jan-2006 15:04"))
		}
		if showRef {
			row = append(row, fmt.Sprintf("hush://%s/%s/%s", m.proj, env, k.Key))
		}
		rows = append(rows, row)
	}

	tbl := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(borderStyle).
		Headers(headers...).
		Rows(rows...).
		Wrap(false).
		StyleFunc(func(row, col int) lipgloss.Style {
			st := lipgloss.NewStyle().Padding(0, 1)
			if row == table.HeaderRow {
				return st.Bold(true).Foreground(txtDim)
			}
			if row == selRow {
				st = st.Background(selBg)
				switch col {
				case 0:
					return st.Bold(true).Foreground(txt)
				case refCol:
					return st.Foreground(accent)
				default:
					return st.Foreground(txtSec)
				}
			}
			if col == 0 {
				return st.Foreground(txtSec)
			}
			return st.Foreground(txtDim)
		})
	if m.width > 12 {
		tbl = tbl.Width(m.width - 4)
	}
	b.WriteString(tbl.Render())
	b.WriteString("\n")

	if end < len(m.keys) {
		b.WriteString(dimStyle.Render(fmt.Sprintf("  ↓ %d more", len(m.keys)-end)))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(dimStyle.Render("Secret values are encrypted and never displayed."))
	b.WriteString("\n")
	return b.String()
}

func (m model) viewEnvTabs(maxWidth int) string {
	tabWidth := func(name string) int { return len(name) + 4 }
	start, end := 0, len(m.envs)
	if maxWidth > 0 {
		total := 0
		for _, e := range m.envs {
			total += tabWidth(e)
		}
		if total > maxWidth {
			budget := max(1, maxWidth-4) // room for "‹ " and " ›"
			start, end = m.envIdx, m.envIdx+1
			used := tabWidth(m.envs[m.envIdx])
			for {
				grew := false
				if end < len(m.envs) && used+tabWidth(m.envs[end]) <= budget {
					used += tabWidth(m.envs[end])
					end++
					grew = true
				}
				if start > 0 && used+tabWidth(m.envs[start-1]) <= budget {
					used += tabWidth(m.envs[start-1])
					start--
					grew = true
				}
				if !grew {
					break
				}
			}
		}
	}

	parts := make([]string, 0, end-start+3)
	if start > 0 {
		parts = append(parts, tabGapStyle.Foreground(txtDim).Render("‹ "))
	}
	for i := start; i < end; i++ {
		label := m.envs[i]
		if maxWidth > 0 && end-start == 1 {
			limit := maxWidth - 4
			if start > 0 {
				limit -= 2
			}
			if end < len(m.envs) {
				limit -= 2
			}
			if limit > 1 && len(label) > limit {
				label = label[:limit-1] + "…"
			}
		}
		if i == m.envIdx {
			st := tabActStyle
			if i == start && start == 0 {
				b := activeTabBorder
				b.BottomLeft = "│"
				st = st.Border(b, true)
			}
			parts = append(parts, st.Render(label))
		} else {
			parts = append(parts, tabIdleStyle.Render(label))
		}
	}
	if end < len(m.envs) {
		parts = append(parts, tabGapStyle.Foreground(txtDim).Render(" ›"))
	}

	row := lipgloss.JoinHorizontal(lipgloss.Bottom, parts...)
	if gap := maxWidth - lipgloss.Width(row); gap > 0 {
		row = lipgloss.JoinHorizontal(lipgloss.Bottom, row, tabGapStyle.Render(strings.Repeat(" ", gap)))
	}
	return row
}

func visibleListRows(bodyH, chrome, total int) int {
	if bodyH <= 0 {
		return 0
	}
	avail := bodyH - chrome
	if total > avail {
		return max(1, avail-2)
	}
	return total
}

func listWindow(idx, total, maxRows int) (int, int) {
	if maxRows <= 0 || total <= maxRows {
		return 0, total
	}
	start := max(0, idx-maxRows/2)
	if start+maxRows > total {
		start = total - maxRows
	}
	return start, start + maxRows
}

func (m model) viewForm() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(m.formTitle))
	b.WriteString("\n")
	if m.formNote != "" {
		b.WriteString(dimStyle.Render(m.formNote))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	for i, ti := range m.inputs {
		lbl := m.labels[i]
		if i == m.focusIdx {
			b.WriteString(accentStyle.Render(lbl))
		} else {
			b.WriteString(secStyle.Render(lbl))
		}
		b.WriteString("\n")
		b.WriteString(ti.View())
		b.WriteString("\n\n")
	}
	return boxStyle.Render(strings.TrimRight(b.String(), "\n")) + "\n"
}

func (m model) viewConfirm() string {
	var b strings.Builder
	b.WriteString(errStyle.Render(m.confirmTitle))
	b.WriteString("\n\n")
	b.WriteString(m.confirmBody)
	b.WriteString("\n")
	return boxStyle.Render(strings.TrimRight(b.String(), "\n")) + "\n"
}

func (m model) viewRecovery() string {
	var b strings.Builder
	b.WriteString(warnStyle.Render(m.recTitle))
	b.WriteString("\n\n")
	b.WriteString(titleStyle.Render(m.recKey))
	b.WriteString("\n\n")
	b.WriteString(secStyle.Render("Save this recovery key offsite. Press enter when done."))
	return recBoxStyle.Render(b.String()) + "\n"
}

func (m model) viewFileTree() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Choose File"))
	b.WriteString(dimStyle.Render("  " + m.fp.CurrentDirectory))
	b.WriteString("\n\n")
	b.WriteString(m.fp.View())
	b.WriteString("\n")
	return b.String()
}

func (m model) viewApplyEditor() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Apply .hrapply (in-memory)"))
	b.WriteString(dimStyle.Render(fmt.Sprintf("  %s / %s", m.proj, m.editorEnv)))
	b.WriteString("\n")
	b.WriteString(dimStyle.Render("Runs atomically with no temp file. Buffer is cleared on submit or cancel."))
	b.WriteString("\n\n")
	b.WriteString(boxStyle.Render(m.editor.View()))
	b.WriteString("\n")
	return b.String()
}

func (m model) viewHints() string {
	switch m.screen {
	case screenProjects:
		return "↑/↓ move · enter open · n new · d delete · i import .bak · r refresh · q quit"
	case screenVault:
		return "↑/↓ key · tab env · a add · u update · s set · d del key · D del env · p apply file · P apply text · i import .env · e export · l lock · q quit"
	case screenForm:
		if m.form == formApplyFile || m.form == formImportEnv {
			return "tab next field · ctrl+o browse files · enter submit · esc cancel"
		}
		return "tab next field · enter submit · esc cancel"
	case screenConfirm:
		return "y confirm · n/esc cancel"
	case screenRecovery:
		return "enter done"
	case screenFileTree:
		return "↑/↓ move · enter select · l/right open dir · h/left back · . hidden · esc cancel"
	case screenApplyEditor:
		return "ctrl+s apply · esc cancel"
	default:
		return ""
	}
}
