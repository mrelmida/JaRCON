package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type PlayersModel struct {
	players       []Player
	selectedIndex int
	isRefreshing  bool
	lastUpdated   time.Time
	
	// Admin action modal states
	activeAction string // "kick", "ban", "pm", ""
	actionInput  textinput.Model
	
	statusMsg string
	err       string
}

func NewPlayersModel() PlayersModel {
	ti := textinput.New()
	ti.CharLimit = 128
	ti.Focus()

	return PlayersModel{
		players:       []Player{},
		selectedIndex: 0,
		actionInput:   ti,
	}
}

func (m *PlayersModel) Refresh(client *RconClient) tea.Cmd {
	if client == nil || client.State() != StateConnected {
		m.err = "Not connected to a server."
		return nil
	}

	m.isRefreshing = true
	m.err = ""
	
	cmdText := "status"
	if client.profile.GameType == "minecraft" {
		cmdText = "list"
	}

	return func() tea.Msg {
		res, _, err := client.Execute(cmdText)
		return playerRefreshResponseMsg{
			rawOutput: res,
			err:       err,
		}
	}
}

func (m PlayersModel) Update(msg tea.Msg, client *RconClient) (PlayersModel, tea.Cmd) {
	var cmd tea.Cmd

	// Handle Modal Dialog Input
	if m.activeAction != "" {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "esc":
				m.activeAction = ""
				m.actionInput.Reset()
				return m, nil
			case "enter":
				val := strings.TrimSpace(m.actionInput.Value())
				if val == "" && m.activeAction != "kick" { // Reason can be empty for kick
					return m, nil
				}

				if len(m.players) == 0 || m.selectedIndex >= len(m.players) {
					m.activeAction = ""
					return m, nil
				}

				player := m.players[m.selectedIndex]
				var command string

				switch m.activeAction {
				case "kick":
					reason := val
					if reason == "" {
						reason = "Kicked by Admin"
					}
					if client.profile.GameType == "minecraft" {
						command = fmt.Sprintf("kick %s %s", player.Name, reason)
					} else {
						// Source engine uses userid
						command = fmt.Sprintf("kickid %s \"%s\"", player.ID, reason)
					}
					m.statusMsg = fmt.Sprintf("Kicked player %s", player.Name)

				case "ban":
					// Minecraft: ban <name> <reason>
					// Source: banid <duration> <userid> kick
					duration := val
					if client.profile.GameType == "minecraft" {
						command = fmt.Sprintf("ban %s Banned by Admin (%s min)", player.Name, duration)
					} else {
						command = fmt.Sprintf("banid %s %s kick", duration, player.ID)
					}
					m.statusMsg = fmt.Sprintf("Banned player %s for %s minutes", player.Name, duration)

				case "pm":
					message := val
					if client.profile.GameType == "minecraft" {
						command = fmt.Sprintf("msg %s %s", player.Name, message)
					} else {
						command = fmt.Sprintf("say [PM to %s]: %s", player.Name, message)
					}
					m.statusMsg = fmt.Sprintf("Sent message to %s", player.Name)
				}

				m.activeAction = ""
				m.actionInput.Reset()

				// Execute the admin action and refresh player list after execution
				rconCmd := command
				return m, func() tea.Msg {
					_, _, err := client.Execute(rconCmd)
					if err != nil {
						return playerActionErrorMsg{err: err}
					}
					// Wait a moment for the server state to reflect, then trigger refresh
					time.Sleep(500 * time.Millisecond)
					return playerActionSuccessMsg{}
				}
			}
		}

		m.actionInput, cmd = m.actionInput.Update(msg)
		return m, cmd
	}

	// Normal List Interaction
	switch msg := msg.(type) {
	case playerRefreshResponseMsg:
		m.isRefreshing = false
		if msg.err != nil {
			m.err = fmt.Sprintf("Failed to refresh players: %s", msg.err)
		} else {
			m.players = ParsePlayers(msg.rawOutput, client.profile.GameType)
			m.lastUpdated = time.Now()
			m.err = ""
			if m.selectedIndex >= len(m.players) {
				m.selectedIndex = 0
			}
		}
		return m, nil

	case playerActionErrorMsg:
		m.err = fmt.Sprintf("Admin action failed: %s", msg.err)
		return m, nil

	case playerActionSuccessMsg:
		// Automatically refresh list on successful action
		return m, m.Refresh(client)

	case tea.KeyMsg:
		switch msg.String() {
		case "up":
			if m.selectedIndex > 0 {
				m.selectedIndex--
			}
		case "down":
			if m.selectedIndex < len(m.players)-1 {
				m.selectedIndex++
			}
		case Keys.PlayerRefresh: // Manual refresh
			m.statusMsg = "Refreshing player list..."
			return m, m.Refresh(client)
		case Keys.PlayerKick: // Kick
			if len(m.players) > 0 {
				m.activeAction = "kick"
				m.actionInput.Placeholder = "Reason for kick (optional)..."
				m.actionInput.Reset()
				m.actionInput.Focus()
				return m, nil
			}
		case Keys.PlayerBan: // Ban
			if len(m.players) > 0 {
				m.activeAction = "ban"
				m.actionInput.Placeholder = "Ban duration in minutes (e.g. 60 or 0 for permanent)..."
				m.actionInput.Reset()
				m.actionInput.Focus()
				return m, nil
			}
		case Keys.PlayerPm: // PM (Private Message / Csay)
			if len(m.players) > 0 {
				m.activeAction = "pm"
				m.actionInput.Placeholder = "Private message text..."
				m.actionInput.Reset()
				m.actionInput.Focus()
				return m, nil
			}
		case Keys.PlayerOp: // Op player
			if len(m.players) > 0 && client != nil && client.profile.GameType == "minecraft" {
				player := m.players[m.selectedIndex]
				m.statusMsg = fmt.Sprintf("Promoting %s to Server Operator (Op)...", player.Name)
				return m, func() tea.Msg {
					_, _, err := client.Execute("op " + player.Name)
					if err != nil {
						return playerActionErrorMsg{err: err}
					}
					return playerActionSuccessMsg{}
				}
			}
		case Keys.PlayerDeop: // Deop player (Shift+O)
			if len(m.players) > 0 && client != nil && client.profile.GameType == "minecraft" {
				player := m.players[m.selectedIndex]
				m.statusMsg = fmt.Sprintf("Demoting %s from Server Operator (De-op)...", player.Name)
				return m, func() tea.Msg {
					_, _, err := client.Execute("deop " + player.Name)
					if err != nil {
						return playerActionErrorMsg{err: err}
					}
					return playerActionSuccessMsg{}
				}
			}
		}
	}

	return m, nil
}

func (m PlayersModel) View(width int, gameType string) string {
	if m.activeAction != "" {
		return m.renderModal()
	}

	var s strings.Builder
	s.WriteString(TitleStyle.Render("Online Player Administration"))
	s.WriteString("\n")

	// Render connection errors
	if m.err != "" {
		s.WriteString(DangerText.Render(m.err) + "\n\n")
		s.WriteString(MutedText.Render("Press [r] to try refreshing manually."))
		return s.String()
	}

	// Status and last updated info
	statusLine := fmt.Sprintf("Online Players: %d", len(m.players))
	if m.isRefreshing {
		statusLine += " (Refreshing...)"
	} else if !m.lastUpdated.IsZero() {
		statusLine += fmt.Sprintf(" | Last Updated: %s", m.lastUpdated.Format("15:04:05"))
	}
	s.WriteString(lipgloss.NewStyle().Foreground(ColorMuted).Render(statusLine) + "\n\n")

	if len(m.players) == 0 {
		if m.isRefreshing {
			s.WriteString(MutedText.Render(" Fetching player list from server..."))
		} else {
			s.WriteString(MutedText.Render(" No players currently online."))
		}
		s.WriteString("\n\n")
		s.WriteString(MutedText.Render("Commands: [r] Refresh Player List"))
		return s.String()
	}

	// Dynamic Layout Table Header
	header := fmt.Sprintf("  %-6s │ %-20s │ %-20s │ %-6s │ %-8s", "ID", "Player Name", "SteamID / UniqueID", "Ping", "Time Connected")
	s.WriteString(TableHeaderStyle.Render(header) + "\n")

	// Render player table body
	for i, p := range m.players {
		pingStr := fmt.Sprintf("%d ms", p.Ping)
		if p.UniqueID == "N/A" {
			pingStr = "N/A"
		}
		
		row := fmt.Sprintf("  %-6s │ %-20s │ %-20s │ %-6s │ %-8s", 
			p.ID, 
			p.Name, 
			p.UniqueID, 
			pingStr, 
			p.Connected)

		var line string
		if i == m.selectedIndex {
			line = SelectedLineStyle.Render("➔" + row[1:])
		} else {
			line = TextStyle.Render(row)
		}
		s.WriteString(line + "\n")
	}

	s.WriteString("\n")
	commandsLine := "Commands: [↑/↓] Select Player  [k] Kick  [b] Ban  [p] Send PM  [r] Force Refresh"
	if gameType == "minecraft" {
		commandsLine += "  [o] Op  [O] De-op"
	}
	s.WriteString(MutedText.Render(commandsLine))
	
	if m.statusMsg != "" {
		s.WriteString("\n\n" + SuccessText.Render("➔ "+m.statusMsg))
	}

	return s.String()
}

func (m PlayersModel) renderModal() string {
	var s strings.Builder

	player := m.players[m.selectedIndex]
	
	actionTitle := ""
	switch m.activeAction {
	case "kick":
		actionTitle = fmt.Sprintf("Kick Player: %s (ID: %s)", player.Name, player.ID)
	case "ban":
		actionTitle = fmt.Sprintf("Ban Player: %s (ID: %s)", player.Name, player.ID)
	case "pm":
		actionTitle = fmt.Sprintf("Send Private Message to %s", player.Name)
	}

	s.WriteString(TitleStyle.Render(actionTitle) + "\n\n")
	s.WriteString(m.actionInput.View() + "\n\n")
	s.WriteString(MutedText.Render("[Enter] Confirm Action  [Esc] Cancel Dialog"))

	return DialogBoxStyle.Render(s.String())
}

// Bubble Tea communication messages
type playerRefreshResponseMsg struct {
	rawOutput string
	err       error
}

type playerActionSuccessMsg struct{}

type playerActionErrorMsg struct {
	err error
}
