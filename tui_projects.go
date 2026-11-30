package main

import (
	"fmt"
	"path"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ======================= Proyectos =======================

func (m *model) loadProjects() {
	m.projects = m.core.Projects()
	m.pcursor = min(m.pcursor, max(0, len(m.projects)-1))
	m.loadWS(m.wsPath)
}

func (m *model) loadWS(rel string) {
	l, err := m.core.WorkspaceList(rel)
	if err != nil {
		rel = ""
		l, _ = m.core.WorkspaceList("")
	}
	m.wsPath, m.wsEntries = rel, l
	m.wcursor = min(m.wcursor, max(0, len(l)-1))
}

func (m *model) approve(answer string) tea.Cmd {
	a := m.core.PendingApproval()
	if a == nil {
		return nil
	}
	if err := m.core.Approve(a.ID, answer); err != nil {
		m.setFlash(err.Error())
		return nil
	}
	switch answer {
	case "always":
		m.setFlash("Permitido. Ya no te preguntará (cámbialo en Ajustes)")
	case "no":
		m.setFlash("Denegado")
	default:
		m.setFlash("Permitido")
	}
	m.renderChat()
	return nil
}

func (m *model) startProjInput(mode, value string) tea.Cmd {
	ti := textinput.New()
	ti.Prompt = "Nombre: "
	ti.CharLimit = 60
	ti.Width = max(16, m.w-12)
	ti.SetValue(value)
	ti.CursorEnd()
	m.pinput, m.pmode = ti, mode
	return m.pinput.Focus()
}

func (m *model) openOrCreateProject(name string) tea.Cmd {
	for _, p := range m.core.Projects() {
		if strings.EqualFold(p.Name, name) || p.ID == name {
			return m.switchProject(p.ID)
		}
	}
	p, err := m.core.CreateProject(name)
	if err != nil {
		m.setFlash(err.Error())
		return nil
	}
	m.afterSwitch()
	m.setFlash("Proyecto creado: " + p.Name + " (" + p.Workspace() + ")")
	return nil
}

func (m *model) afterSwitch() {
	m.wsPath, m.wcursor = "", 0
	m.partial, m.chatRoute = "", ""
	m.loadProjects()
	m.renderChat()
}

func (m *model) switchProject(id string) tea.Cmd {
	if err := m.core.SwitchProject(id); err != nil {
		m.setFlash(err.Error())
		return nil
	}
	m.afterSwitch()
	m.setFlash("Proyecto: " + m.core.Project().Name)
	return m.switchTab(tabChat)
}

func (m *model) projAction(what, arg string) tea.Cmd {
	cur := func() *ProjectInfo {
		if m.pcursor < len(m.projects) {
			return &m.projects[m.pcursor]
		}
		return nil
	}
	switch what {
	case "row":
		var n int
		fmt.Sscan(arg, &n)
		if n == m.pcursor && !m.pfocusWS {
			return m.projAction("open", "")
		}
		m.pcursor, m.pconfirm, m.pfocusWS = n, "", false
	case "open":
		if p := cur(); p != nil {
			return m.switchProject(p.ID)
		}
	case "new":
		return m.startProjInput("new", "")
	case "rename":
		if p := cur(); p != nil {
			return m.startProjInput("rename", p.Name)
		}
	case "del", "delall":
		p := cur()
		if p == nil {
			return nil
		}
		if p.ID == defaultProject {
			m.setFlash("El proyecto General no se puede borrar")
			return nil
		}
		if m.pconfirm != what+":"+p.ID {
			m.pconfirm = what + ":" + p.ID
			if what == "del" {
				m.setFlash("Pulsa otra vez para borrar «" + p.Name + "» (su carpeta se queda en el PC)")
			} else {
				m.setFlash("Pulsa otra vez para borrar «" + p.Name + "» Y su carpeta " + p.Workspace)
			}
			return nil
		}
		m.pconfirm = ""
		if err := m.core.DeleteProject(p.ID, what == "delall"); err != nil {
			m.setFlash(err.Error())
		} else {
			m.setFlash("Proyecto borrado")
		}
		m.afterSwitch()
	case "folder":
		if err := openURL(m.core.Workspace()); err != nil {
			m.setFlash(err.Error() + " · Carpeta: " + m.core.Workspace())
		}
	case "ws":
		var n int
		fmt.Sscan(arg, &n)
		m.pfocusWS = true
		if n == m.wcursor {
			return m.wsOpen()
		}
		m.wcursor = n
	case "up":
		m.wcursor = 0
		m.loadWS(path.Dir(m.wsPath))
		if m.wsPath == "." {
			m.loadWS("")
		}
	}
	return nil
}

func (m *model) wsOpen() tea.Cmd {
	if m.wcursor >= len(m.wsEntries) {
		return nil
	}
	e := m.wsEntries[m.wcursor]
	if e.Dir {
		m.wcursor = 0
		m.loadWS(e.Path)
		return nil
	}
	p, err := m.core.wsPath(e.Path)
	if err != nil {
		m.setFlash(err.Error())
		return nil
	}
	if err := openURL(p); err != nil {
		m.setFlash("Ruta: " + p)
	} else {
		m.setFlash("Abriendo " + e.Name)
	}
	return nil
}

func (m *model) keyProjects(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	if m.pmode != "" {
		switch s {
		case "esc":
			m.pmode = ""
			return nil
		case "enter":
			name := strings.TrimSpace(m.pinput.Value())
			mode := m.pmode
			m.pmode = ""
			if mode == "new" {
				return m.openOrCreateProject(name)
			}
			if p := m.pcursor; p < len(m.projects) {
				if err := m.core.RenameProject(m.projects[p].ID, name); err != nil {
					m.setFlash(err.Error())
				} else {
					m.setFlash("Renombrado")
				}
			}
			m.loadProjects()
			return nil
		}
		var c tea.Cmd
		m.pinput, c = m.pinput.Update(k)
		return c
	}
	if s != "d" && s != "D" {
		m.pconfirm = ""
	}
	switch s {
	case "up", "k":
		if m.pfocusWS {
			if m.wcursor == 0 {
				m.pfocusWS = false
			} else {
				m.wcursor--
			}
		} else {
			m.pcursor = max(0, m.pcursor-1)
		}
	case "down", "j":
		if m.pfocusWS {
			m.wcursor = min(max(0, len(m.wsEntries)-1), m.wcursor+1)
		} else if m.pcursor >= len(m.projects)-1 && len(m.wsEntries) > 0 {
			m.pfocusWS, m.wcursor = true, 0
		} else {
			m.pcursor = min(len(m.projects)-1, m.pcursor+1)
		}
	case "enter", "o":
		if m.pfocusWS {
			return m.wsOpen()
		}
		return m.projAction("open", "")
	case "backspace", "left", "h":
		if m.pfocusWS && m.wsPath != "" {
			return m.projAction("up", "")
		}
	case "n":
		return m.projAction("new", "")
	case "r":
		return m.projAction("rename", "")
	case "d":
		return m.projAction("del", "")
	case "D":
		return m.projAction("delall", "")
	case "f":
		return m.projAction("folder", "")
	case "g":
		m.loadProjects()
	}
	return nil
}

func (m *model) viewProjects(height int) string {
	var sb strings.Builder
	sb.WriteString(row(m.w,
		m.btn("proj:open:", "Abrir", sBtnPri), m.btn("proj:new:", "＋ Nuevo", sBtn), m.btn("proj:rename:", "Renombrar", sBtn),
		m.btn("proj:del:", "Borrar", sBtnBad), m.btn("proj:folder:", "Abrir carpeta", sBtn)) + "\n")
	if m.pmode != "" {
		t := "Nuevo proyecto"
		if m.pmode == "rename" {
			t = "Renombrar proyecto"
		}
		sb.WriteString(sCardOn.Width(min(m.w-2, 80)).Render(sTitle.Render(t)+"\n"+m.pinput.View()+"\n"+sDim.Render("Enter guardar · Esc cancelar")) + "\n")
	}
	for i, p := range m.projects {
		mark := "  "
		name := p.Name
		if p.Current {
			name += " ●"
		}
		if i == m.pcursor && !m.pfocusWS {
			mark = sSel.Render("▸ ")
			name = sSel.Render(name)
		} else if p.Current {
			name = sOK.Render(name)
		}
		meta := fmt.Sprintf("%d mensajes · %s", p.Messages, p.Workspace)
		line := mark + "📁 " + name + "  " + sDim.Render(truncate(meta, max(10, m.w-lipgloss.Width(name)-10)))
		sb.WriteString(m.mark(fmt.Sprintf("proj:row:%d", i), line) + "\n")
	}
	cur := m.core.Project()
	where := "/" + m.wsPath
	sb.WriteString("\n" + sTitle.Render("💻 Carpeta de trabajo de «"+cur.Name+"»") + " " + sDim.Render(truncate(where, 40)) + "\n")
	if m.wsPath != "" {
		sb.WriteString(m.btn("proj:up:", "⬑ Subir", sBtn) + "\n")
	}
	used := lipgloss.Height(sb.String())
	rows := max(2, height-used-1)
	if len(m.wsEntries) == 0 {
		sb.WriteString(sDim.Render(lipgloss.NewStyle().Width(m.w).Render("  Vacía. Pide algo en el chat, por ejemplo: «crea un script que descargue el tiempo de mañana y guárdalo».")))
		return sb.String()
	}
	start := 0
	if m.wcursor >= rows {
		start = m.wcursor - rows + 1
	}
	for i := start; i < len(m.wsEntries) && i < start+rows; i++ {
		e := m.wsEntries[i]
		icon := "📄"
		meta := humanSize(e.Size)
		if e.Dir {
			icon, meta = "📁", ""
		}
		name := truncate(e.Name, max(10, m.w-16))
		mark := "  "
		if m.pfocusWS && i == m.wcursor {
			mark, name = sSel.Render("▸ "), sSel.Render(name)
		}
		sb.WriteString(m.mark(fmt.Sprintf("proj:ws:%d", i), mark+icon+" "+name+" "+sDim.Render(meta)) + "\n")
	}
	return sb.String()
}

// toolPreview muestra las primeras líneas de la salida de una herramienta.
func toolPreview(s string, lines, w int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	ls := strings.Split(s, "\n")
	var out []string
	for _, l := range ls {
		if len(out) >= lines {
			break
		}
		out = append(out, "    "+truncate(strings.TrimRight(l, "\r "), max(10, w)))
	}
	if len(ls) > lines {
		out = append(out, fmt.Sprintf("    … (%d líneas)", len(ls)))
	}
	return strings.Join(out, "\n")
}
