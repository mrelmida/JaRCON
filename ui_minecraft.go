package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type MinecraftGamerule struct {
	Name  string
	Value string
	Type  string // "bool" or "int"
}

type MinecraftModel struct {
	rules         []MinecraftGamerule
	selectedIndex int
	isRefreshing  bool
	lastUpdated   string
	
	// Edit modal state (for int values like randomTickSpeed)
	activeEditRule *MinecraftGamerule
	editInput      textinput.Model
	
	statusMsg string
	err       string
}

func NewMinecraftModel() MinecraftModel {
	ti := textinput.New()
	ti.CharLimit = 16
	ti.Focus()

	return MinecraftModel{
		rules: []MinecraftGamerule{},
		editInput: ti,
	}
}

func (m *MinecraftModel) Refresh(client *RconClient) tea.Cmd {
	if client == nil || client.State() != StateConnected {
		m.err = "Not connected to a Minecraft server."
		return nil
	}

	m.isRefreshing = true
	m.err = ""

	return func() tea.Msg {
		defaultRules := []MinecraftGamerule{
			{Name: "keepInventory", Type: "bool"},
			{Name: "doDaylightCycle", Type: "bool"},
			{Name: "doMobSpawning", Type: "bool"},
			{Name: "mobGriefing", Type: "bool"},
			{Name: "doFireTick", Type: "bool"},
			{Name: "doWeatherCycle", Type: "bool"},
			{Name: "naturalRegeneration", Type: "bool"},
			{Name: "randomTickSpeed", Type: "int"},
			{Name: "commandBlockOutput", Type: "bool"},
			{Name: "spawnRadius", Type: "int"},
		}

		var updatedRules []MinecraftGamerule
		for _, r := range defaultRules {
			res, _, err := client.Execute("gamerule " + r.Name)
			if err == nil {
				r.Value = parseGameruleValue(res)
				updatedRules = append(updatedRules, r)
			} else {
				r.Value = "Unknown"
				updatedRules = append(updatedRules, r)
			}
		}

		return gamerulesRefreshMsg{rules: updatedRules}
	}
}

var gameruleValRegex = regexp.MustCompile(`(?i)(?:is currently:|is|value|=)\s*([^\s]+)`)

func parseGameruleValue(raw string) string {
	raw = strings.TrimSpace(raw)
	matches := gameruleValRegex.FindStringSubmatch(raw)
	if len(matches) > 1 {
		return matches[1]
	}
	parts := strings.Fields(raw)
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return "Unknown"
}

func (m MinecraftModel) Update(msg tea.Msg, client *RconClient) (MinecraftModel, tea.Cmd) {
	var cmd tea.Cmd

	// Editing integer gamerule modal
	if m.activeEditRule != nil {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "esc":
				m.activeEditRule = nil
				m.editInput.Reset()
				return m, nil
			case "enter":
				val := strings.TrimSpace(m.editInput.Value())
				if val == "" {
					return m, nil
				}

				ruleName := m.activeEditRule.Name
				m.activeEditRule = nil
				m.editInput.Reset()
				m.statusMsg = fmt.Sprintf("Setting gamerule %s to %s...", ruleName, val)

				return m, func() tea.Msg {
					_, _, err := client.Execute(fmt.Sprintf("gamerule %s %s", ruleName, val))
					if err != nil {
						return mcActionErrorMsg{err: err}
					}
					return mcActionSuccessMsg{msg: fmt.Sprintf("Gamerule %s updated to %s", ruleName, val)}
				}
			}
		}
		m.editInput, cmd = m.editInput.Update(msg)
		return m, cmd
	}

	// General Panel Interaction
	switch msg := msg.(type) {
	case gamerulesRefreshMsg:
		m.isRefreshing = false
		m.rules = msg.rules
		m.lastUpdated = time.Now().Format("15:04:05")
		return m, nil

	case mcActionSuccessMsg:
		m.statusMsg = msg.msg
		return m, m.Refresh(client)

	case mcActionErrorMsg:
		m.err = fmt.Sprintf("Minecraft operation failed: %s", msg.err)
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "up":
			if m.selectedIndex > 0 {
				m.selectedIndex--
			}
		case "down":
			if m.selectedIndex < len(m.rules)-1 {
				m.selectedIndex++
			}
		case "r": // Manual refresh
			m.statusMsg = "Refreshing gamerules..."
			return m, m.Refresh(client)

		case "enter": // Toggle or Edit selected gamerule
			if len(m.rules) == 0 || m.selectedIndex >= len(m.rules) {
				return m, nil
			}
			rule := m.rules[m.selectedIndex]
			if rule.Type == "bool" {
				newValue := "true"
				if rule.Value == "true" {
					newValue = "false"
				}
				m.statusMsg = fmt.Sprintf("Toggling gamerule %s...", rule.Name)
				return m, func() tea.Msg {
					_, _, err := client.Execute(fmt.Sprintf("gamerule %s %s", rule.Name, newValue))
					if err != nil {
						return mcActionErrorMsg{err: err}
					}
					return mcActionSuccessMsg{msg: fmt.Sprintf("Gamerule %s toggled to %s", rule.Name, newValue)}
				}
			} else {
				// Type int: trigger overlay input prompt
				m.activeEditRule = &m.rules[m.selectedIndex]
				m.editInput.Placeholder = fmt.Sprintf("Enter new numeric value for %s...", rule.Name)
				m.editInput.Reset()
				m.editInput.Focus()
				return m, nil
			}

		// Minecraft Quick Action Server Commands
		case Keys.McSaveAll: // Save World
			m.statusMsg = "Forcing world save to disk..."
			return m, func() tea.Msg {
				res, _, err := client.Execute("save-all")
				if err != nil {
					return mcActionErrorMsg{err: err}
				}
				return mcActionSuccessMsg{msg: res}
			}
		case Keys.McWhitelist: // Toggle Whitelist Enforced State
			m.statusMsg = "Toggling whitelist status..."
			return m, func() tea.Msg {
				// Query status first
				res, _, err := client.Execute("whitelist list")
				action := "on"
				if err == nil && !strings.Contains(res, "disabled") && strings.Contains(res, "whitelist") {
					action = "off"
				}
				res2, _, err := client.Execute("whitelist " + action)
				if err != nil {
					return mcActionErrorMsg{err: err}
				}
				return mcActionSuccessMsg{msg: res2}
			}
		case Keys.McReload: // Reload whitelist configs
			m.statusMsg = "Reloading whitelist..."
			return m, func() tea.Msg {
				res, _, err := client.Execute("whitelist reload")
				if err != nil {
					return mcActionErrorMsg{err: err}
				}
				return mcActionSuccessMsg{msg: res}
			}
		case Keys.McStop: // Stop Server
			m.statusMsg = "Stopping Minecraft server..."
			return m, func() tea.Msg {
				res, _, err := client.Execute("stop")
				if err != nil {
					return mcActionErrorMsg{err: err}
				}
				return mcActionSuccessMsg{msg: res}
			}
		}
	}

	return m, nil
}

func (m MinecraftModel) View(width int) string {
	if m.activeEditRule != nil {
		return m.renderEditModal()
	}

	var s strings.Builder
	s.WriteString(TitleStyle.Render("Minecraft Server Operations Panel"))
	s.WriteString("\n")

	if m.err != "" {
		s.WriteString(DangerText.Render(m.err) + "\n\n")
	}

	// Gamerules List and Commands side-by-side
	leftPaneWidth := 50
	
	// Left pane: Gamerules List
	var left strings.Builder
	left.WriteString(PrimaryText.Render("Minecraft Gamerules Configurator") + "\n")
	statusLine := "Rules Loaded"
	if m.isRefreshing {
		statusLine = "Refreshing..."
	} else if m.lastUpdated != "" {
		statusLine = "Updated: " + m.lastUpdated
	}
	left.WriteString(lipgloss.NewStyle().Foreground(ColorMuted).Render(statusLine) + "\n\n")

	if len(m.rules) == 0 {
		if m.isRefreshing {
			left.WriteString(MutedText.Render(" Querying server gamerules..."))
		} else {
			left.WriteString(MutedText.Render(" No gamerules loaded. Check connection."))
		}
	} else {
		// Table layout
		left.WriteString(TableHeaderStyle.Render(fmt.Sprintf("  %-25s │ %s", "Gamerule Key", "Value")) + "\n")
		for i, r := range m.rules {
			valStyle := TextStyle
			if r.Value == "true" {
				valStyle = SuccessText
			} else if r.Value == "false" {
				valStyle = DangerText
			}
			
			row := fmt.Sprintf("  %-25s │ %s", r.Name, valStyle.Render(r.Value))
			var line string
			if i == m.selectedIndex {
				line = SelectedLineStyle.Render("➔" + row[1:])
			} else {
				line = row
			}
			left.WriteString(line + "\n")
		}
	}
	left.WriteString("\n" + MutedText.Render("[↑/↓] Navigate  [Enter] Toggle/Edit Rule  [r] Refresh"))

	// Right pane: Quick Actions & Operations
	var right strings.Builder
	right.WriteString(PrimaryText.Render("Server Quick Actions") + "\n")
	right.WriteString(MutedText.Render("One-key operations panel") + "\n\n")

	right.WriteString(PrimaryAccentText("[s]") + TextStyle.Render(" Force World Save   ") + MutedText.Render("(save-all)") + "\n\n")
	right.WriteString(PrimaryAccentText("[w]") + TextStyle.Render(" Toggle Whitelist  ") + MutedText.Render("(whitelist on/off)") + "\n\n")
	right.WriteString(PrimaryAccentText("[l]") + TextStyle.Render(" Reload Whitelist   ") + MutedText.Render("(whitelist reload)") + "\n\n")
	right.WriteString(PrimaryAccentText("[x]") + DangerText.Render(" Stop Server       ") + MutedText.Render("(stop)") + "\n\n")
	
	right.WriteString("\n" + PrimaryText.Render("Administration Info:") + "\n")
	right.WriteString("  - Op: Go to Players Tab, select\n")
	right.WriteString("    a player, and press [o] to Op,\n")
	right.WriteString("    or [O] to De-op them.\n")

	// Render side-by-side using Lip Gloss horizontal join
	cols := lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(leftPaneWidth).Render(left.String()),
		lipgloss.NewStyle().PaddingLeft(4).Render(right.String()),
	)
	s.WriteString(cols + "\n")

	if m.statusMsg != "" {
		s.WriteString("\n" + SuccessText.Render("➔ "+m.statusMsg))
	}

	return s.String()
}

func (m MinecraftModel) renderEditModal() string {
	var s strings.Builder
	s.WriteString(TitleStyle.Render(fmt.Sprintf("Edit Gamerule: %s", m.activeEditRule.Name)) + "\n\n")
	s.WriteString(m.editInput.View() + "\n\n")
	s.WriteString(MutedText.Render("[Enter] Save Value  [Esc] Cancel"))
	return DialogBoxStyle.Render(s.String())
}

// Bubble Tea communication messages
type gamerulesRefreshMsg struct {
	rules []MinecraftGamerule
}

type mcActionSuccessMsg struct {
	msg string
}

type mcActionErrorMsg struct {
	err error
}
