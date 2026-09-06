// Package tui implements the primary operator interface: a keyboard-only
// terminal dashboard built with Bubble Tea. It is the interface of
// record for this project — designed to work over SSH or a raw serial
// console on a recovery laptop that may have no browser, no mouse, and
// a flaky/high-latency link back to wherever the operator is sitting.
//
// UX principles (see docs/UX_NOTES.md for the full research writeup):
//   - single-keystroke navigation, no mouse required
//   - color-coded status (green=healthy, yellow=degraded, red=failed)
//     that also degrades gracefully to plain text on limited terminals
//   - destructive actions always require a confirmation screen AND a
//     hardware key touch (internal/yubikey) — there is no "undo" on a
//     re-image
package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type ServiceStatus struct {
	Name    string
	Healthy bool
	Detail  string
}

type Model struct {
	services      []ServiceStatus
	leases        []LeaseRow
	cursor        int
	confirmingCmd string
	lastUpdated   time.Time
	quitting      bool
}

type LeaseRow struct {
	MAC      string
	IP       string
	Hostname string
	PXE      bool
}

func NewModel() Model {
	return Model{
		services: []ServiceStatus{
			{Name: "DHCP", Healthy: false, Detail: "not started"},
			{Name: "TFTP", Healthy: false, Detail: "not started"},
			{Name: "DNS", Healthy: false, Detail: "not started"},
			{Name: "YubiKey", Healthy: false, Detail: "not present"},
		},
		lastUpdated: time.Now(),
	}
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			m.quitting = true
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.leases)-1 {
				m.cursor++
			}
		case "r":
			if m.confirmingCmd == "" && len(m.leases) > 0 {
				m.confirmingCmd = "reimage:" + m.leases[m.cursor].Hostname
			}
		case "y":
			if m.confirmingCmd != "" {
				// In the real app this dispatches to internal/yubikey for a
				// hardware-signed confirmation before anything destructive runs.
				m.confirmingCmd = ""
			}
		case "n", "esc":
			m.confirmingCmd = ""
		}
	case StatusTick:
		m.services = msg.Services
		m.leases = msg.Leases
		m.lastUpdated = time.Now()
	}
	return m, nil
}

// StatusTick is emitted periodically by the controller to refresh the
// dashboard with live service health and DHCP lease state.
type StatusTick struct {
	Services []ServiceStatus
	Leases   []LeaseRow
}

var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("62")).Padding(0, 1)
	healthyOK   = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	healthyBad  = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	dim         = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	selectedRow = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
	warnBanner  = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("214")).Bold(true).Padding(0, 1)
)

func (m Model) View() string {
	if m.quitting {
		return "recovery controller: shutting down (services remain running in background)\n"
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render(" AIR-GAPPED RECOVERY MATRIX ") + "  " + dim.Render(m.lastUpdated.Format("15:04:05")) + "\n\n")

	b.WriteString("SERVICES\n")
	for _, s := range m.services {
		icon, style := "●", healthyBad
		if s.Healthy {
			style = healthyOK
		}
		fmt.Fprintf(&b, "  %s %-8s %s\n", style.Render(icon), s.Name, dim.Render(s.Detail))
	}

	b.WriteString("\nDHCP LEASES / PXE CLIENTS (↑/↓ select, r=reimage, q=quit)\n")
	if len(m.leases) == 0 {
		b.WriteString(dim.Render("  (none yet — waiting for a target to PXE boot)\n"))
	}
	for i, l := range m.leases {
		row := fmt.Sprintf("  %-17s %-15s %-20s pxe=%v", l.MAC, l.IP, l.Hostname, l.PXE)
		if i == m.cursor {
			b.WriteString(selectedRow.Render("> "+row) + "\n")
		} else {
			b.WriteString("  " + row + "\n")
		}
	}

	if m.confirmingCmd != "" {
		b.WriteString("\n" + warnBanner.Render(fmt.Sprintf(
			" CONFIRM: %s — requires YubiKey touch. Press [y] to sign & proceed, [n] to cancel. ",
			m.confirmingCmd)) + "\n")
	}

	return b.String()
}

// NewProgram creates the underlying Bubble Tea program without running it,
// so callers (e.g. cmd/controller's `tui` subcommand) can wire in an
// external data source — such as polling the localhost API that
// `controller serve` exposes — via p.Send(StatusTick{...}) from a
// separate goroutine before calling p.Run().
func NewProgram() *tea.Program {
	return tea.NewProgram(NewModel())
}

// Run starts the Bubble Tea program and blocks until it exits. This is
// the simple standalone entrypoint with no external data feed — it will
// always show every service as "not started" since nothing sends it
// StatusTick messages. Prefer wiring NewProgram() to a live poller
// (see cmd/controller/main.go) for a dashboard with real status.
func Run() error {
	_, err := NewProgram().Run()
	return err
}
