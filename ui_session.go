package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type SessionFormIndex int

const (
	FormName SessionFormIndex = iota
	FormHost
	FormPort
	FormPassword
	FormGameType
	FormSubmit
	FormCancel
)

type SessionModel struct {
	servers        []ServerProfile
	selectedIndex  int
	isEditing      bool
	editingID      string
	inputs         []textinput.Model
	focusIndex     SessionFormIndex
	gameTypeSource bool // true = source, false = minecraft
	err            string
	serverStatuses map[string]ServerStatus
}

func NewSessionModel(servers []ServerProfile) SessionModel {
	inputs := make([]textinput.Model, 4)
	for i := range inputs {
		inputs[i] = textinput.New()
		inputs[i].CharLimit = 64
	}

	inputs[FormName].Placeholder = "Server Name"
	inputs[FormHost].Placeholder = "127.0.0.1"
	inputs[FormPort].Placeholder = "27015"
	inputs[FormPort].CharLimit = 5
	inputs[FormPassword].Placeholder = "RCON Password"
	inputs[FormPassword].EchoMode = textinput.EchoPassword
	inputs[FormPassword].EchoCharacter = '•'

	return SessionModel{
		servers:        servers,
		selectedIndex:  0,
		inputs:         inputs,
		focusIndex:     FormName,
		gameTypeSource: true,
		serverStatuses: make(map[string]ServerStatus),
	}
}

func (m *SessionModel) resetForm() {
	for i := range m.inputs {
		m.inputs[i].Reset()
		m.inputs[i].Blur()
	}
	m.focusIndex = FormName
	m.inputs[FormName].Focus()
	m.gameTypeSource = true
	m.isEditing = false
	m.editingID = ""
	m.err = ""
}

func (m *SessionModel) setupEdit(profile ServerProfile) {
	m.resetForm()
	m.isEditing = true
	m.editingID = profile.ID
	m.inputs[FormName].SetValue(profile.Name)
	m.inputs[FormHost].SetValue(profile.Host)
	m.inputs[FormPort].SetValue(profile.Port)
	m.inputs[FormPassword].SetValue(profile.Password)
	m.gameTypeSource = profile.GameType == "source"
	m.inputs[FormName].Focus()
}

func (m SessionModel) Update(msg tea.Msg) (SessionModel, tea.Cmd) {
	var cmd tea.Cmd
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case refreshServerStatusMsg:
		if m.serverStatuses == nil {
			m.serverStatuses = make(map[string]ServerStatus)
		}
		m.serverStatuses[msg.serverID] = msg.status
		return m, nil
	case tickMsg:
		var refreshCmds []tea.Cmd
		for _, s := range m.servers {
			refreshCmds = append(refreshCmds, queryServerStatus(s))
		}
		return m, tea.Batch(refreshCmds...)
	}

	if m.isEditing {
		// Handle Form input
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "esc":
				m.resetForm()
				return m, nil

			case "tab", "shift+tab":
				s := msg.String()
				if m.focusIndex < 4 {
					m.inputs[m.focusIndex].Blur()
				}

				if s == "tab" {
					m.focusIndex++
					if m.focusIndex > FormCancel {
						m.focusIndex = FormName
					}
				} else {
					m.focusIndex--
					if m.focusIndex < FormName {
						m.focusIndex = FormCancel
					}
				}

				if m.focusIndex < 4 {
					m.inputs[m.focusIndex].Focus()
				}

			case "up":
				if m.focusIndex < 4 {
					m.inputs[m.focusIndex].Blur()
				}
				m.focusIndex--
				if m.focusIndex < FormName {
					m.focusIndex = FormCancel
				}
				if m.focusIndex < 4 {
					m.inputs[m.focusIndex].Focus()
				}

			case "down":
				if m.focusIndex < 4 {
					m.inputs[m.focusIndex].Blur()
				}
				m.focusIndex++
				if m.focusIndex > FormCancel {
					m.focusIndex = FormName
				}
				if m.focusIndex < 4 {
					m.inputs[m.focusIndex].Focus()
				}

			case "left", "right":
				if m.focusIndex == FormGameType {
					m.gameTypeSource = !m.gameTypeSource
				} else if m.focusIndex == FormSubmit || m.focusIndex == FormCancel {
					if m.focusIndex == FormSubmit {
						m.focusIndex = FormCancel
					} else {
						m.focusIndex = FormSubmit
					}
				}

			case "enter":
				if m.focusIndex == FormCancel {
					m.resetForm()
					return m, nil
				}
				
				if m.focusIndex == FormSubmit || m.focusIndex == FormPassword || m.focusIndex == FormPort {
					// Validate and Save
					name := strings.TrimSpace(m.inputs[FormName].Value())
					host := strings.TrimSpace(m.inputs[FormHost].Value())
					portStr := strings.TrimSpace(m.inputs[FormPort].Value())
					pwd := m.inputs[FormPassword].Value()

					if name == "" || host == "" || portStr == "" || pwd == "" {
						m.err = "All fields are required"
						return m, nil
					}

					if _, err := strconv.Atoi(portStr); err != nil {
						m.err = "Port must be a number"
						return m, nil
					}

					gameType := "source"
					if !m.gameTypeSource {
						gameType = "minecraft"
					}

					newProfile := ServerProfile{
						ID:       m.editingID,
						Name:     name,
						Host:     host,
						Port:     portStr,
						Password: pwd,
						GameType: gameType,
					}

					if m.editingID == "" {
						// Add new
						newProfile.ID = fmt.Sprintf("%d", time.Now().UnixNano())
						m.servers = append(m.servers, newProfile)
					} else {
						// Edit existing
						for idx, s := range m.servers {
							if s.ID == m.editingID {
								m.servers[idx] = newProfile
								break
							}
						}
					}

					// Trigger Save Config Msg
					m.resetForm()
					return m, func() tea.Msg { return saveConfigMsg{servers: m.servers} }
				}
			}
		}

		// Update inputs
		if m.focusIndex < 4 {
			m.inputs[m.focusIndex], cmd = m.inputs[m.focusIndex].Update(msg)
			cmds = append(cmds, cmd)
		}
	} else {
		// Handle Server List Navigation
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "up", "k":
				if m.selectedIndex > 0 {
					m.selectedIndex--
				}
			case "down", "j":
				if m.selectedIndex < len(m.servers)-1 {
					m.selectedIndex++
				}
			case "a": // Add new server
				m.resetForm()
				m.isEditing = true
				m.inputs[FormName].Focus()
			case "e": // Edit server
				if len(m.servers) > 0 {
					m.setupEdit(m.servers[m.selectedIndex])
				}
			case "d": // Delete server
				if len(m.servers) > 0 {
					m.servers = append(m.servers[:m.selectedIndex], m.servers[m.selectedIndex+1:]...)
					if m.selectedIndex >= len(m.servers) && len(m.servers) > 0 {
						m.selectedIndex = len(m.servers) - 1
					}
					return m, func() tea.Msg { return saveConfigMsg{servers: m.servers} }
				}
			case "enter": // Connect
				if len(m.servers) > 0 {
					profile := m.servers[m.selectedIndex]
					return m, func() tea.Msg { return connectAttemptMsg{profile: profile} }
				}
			}
		}
	}

	return m, tea.Batch(cmds...)
}

func (m SessionModel) View(width int) string {
	if m.isEditing {
		return m.renderForm(width)
	}

	var s strings.Builder
	s.WriteString(TitleStyle.Render("Saved Server Profiles"))
	s.WriteString("\n")
	s.WriteString(SubtitleStyle.Render("Select a profile and press [Enter] to connect, or use [a]dd, [e]dit, [d]elete."))
	s.WriteString("\n\n")

	if len(m.servers) == 0 {
		s.WriteString(MutedText.Render(" No saved profiles. Press [a] to add a new server."))
		s.WriteString("\n")
		return AppContainer.Render(s.String())
	}

	header := fmt.Sprintf("   %-20s │ %-22s │ %-10s │ %-8s │ %-8s", "SERVER NAME", "ADDRESS", "STATUS", "PLAYERS", "PING")
	s.WriteString(TableHeaderStyle.Render(header) + "\n")

	for i, server := range m.servers {
		status, exists := m.serverStatuses[server.ID]
		statusStr := "PENDING"
		playersStr := "-"
		latencyStr := "-"

		if exists {
			if status.Online {
				statusStr = "ONLINE"
				playersStr = status.PlayerCount
				latencyStr = status.Latency.String()
			} else {
				statusStr = "OFFLINE"
				playersStr = "N/A"
				latencyStr = "N/A"
			}
		}

		colName := fmt.Sprintf("%-20s", truncate(server.Name, 20))
		colAddr := fmt.Sprintf("%-22s", truncate(server.Host+":"+server.Port, 22))
		colStatus := fmt.Sprintf("%-10s", statusStr)
		colPlayers := fmt.Sprintf("%-8s", playersStr)
		colLatency := fmt.Sprintf("%-8s", latencyStr)

		styledStatus := MutedText.Render(colStatus)
		styledPlayers := TextStyle.Render(colPlayers)
		styledLatency := MutedText.Render(colLatency)

		if exists {
			if status.Online {
				styledStatus = SuccessText.Render(colStatus)
				if status.Latency > 150*time.Millisecond {
					styledLatency = WarningText.Render(colLatency)
				} else {
					styledLatency = SuccessText.Render(colLatency)
				}
			} else {
				styledStatus = DangerText.Render(colStatus)
				styledPlayers = DangerText.Render(colPlayers)
				styledLatency = DangerText.Render(colLatency)
			}
		}

		infoStr := fmt.Sprintf(" %s │ %s │ %s │ %s │ %s", 
			colName, colAddr, styledStatus, styledPlayers, styledLatency)

		var line string
		if i == m.selectedIndex {
			line = SelectedLineStyle.Render("➔" + infoStr[1:])
		} else {
			line = " " + infoStr
		}
		s.WriteString(line + "\n")
	}

	s.WriteString("\n")
	s.WriteString(MutedText.Render("Commands: [↑/↓] Navigate  [Enter] Connect  [a] Add  [e] Edit  [d] Delete"))
	s.WriteString("\n")

	return s.String()
}

func (m SessionModel) renderForm(width int) string {
	var s strings.Builder

	title := "Add Server Profile"
	if m.editingID != "" {
		title = "Edit Server Profile"
	}
	s.WriteString(TitleStyle.Render(title))
	s.WriteString("\n")

	if m.err != "" {
		s.WriteString(DangerText.Render("Error: "+m.err) + "\n\n")
	} else {
		s.WriteString("\n")
	}

	fields := []string{"Nickname:", "IP/Hostname:", "RCON Port:", "Password:"}
	for i := range m.inputs {
		fieldName := fields[i]
		
		// Style focused input
		var fieldStr string
		if m.focusIndex == SessionFormIndex(i) {
			fieldStr = fmt.Sprintf("  %s\n  %s", 
				MutedText.Render(fieldName), 
				m.inputs[i].View())
		} else {
			fieldStr = fmt.Sprintf("  %s\n  %s", 
				MutedText.Render(fieldName), 
				m.inputs[i].View())
		}
		s.WriteString(fieldStr + "\n\n")
	}

	// Game Type Selector
	s.WriteString("  " + MutedText.Render("Game Server Type:") + "\n")
	sourceOpt := " ( ) Source Engine "
	mcOpt := " ( ) Minecraft "
	if m.gameTypeSource {
		sourceOpt = " (•) Source Engine "
	} else {
		mcOpt = " (•) Minecraft "
	}

	if m.focusIndex == FormGameType {
		s.WriteString("  " + PrimaryText.Render(sourceOpt) + MutedText.Render(mcOpt) + "\n\n")
	} else {
		s.WriteString("  " + TextStyle.Render(sourceOpt) + TextStyle.Render(mcOpt) + "\n\n")
	}

	// Buttons
	saveBtn := " [ Save ] "
	cancelBtn := " [ Cancel ] "

	if m.focusIndex == FormSubmit {
		saveBtn = ActiveButtonStyle.Render("[ Save ]")
		cancelBtn = ButtonStyle.Render("[ Cancel ]")
	} else if m.focusIndex == FormCancel {
		saveBtn = ButtonStyle.Render("[ Save ]")
		cancelBtn = ActiveButtonStyle.Render("[ Cancel ]")
	} else {
		saveBtn = ButtonStyle.Render("[ Save ]")
		cancelBtn = ButtonStyle.Render("[ Cancel ]")
	}

	s.WriteString("  " + saveBtn + " " + cancelBtn + "\n\n")
	s.WriteString(MutedText.Render("  [Tab/Shift+Tab] Navigate Fields  [Esc] Cancel"))

	// Center-align dialog inside border
	dialogContent := s.String()
	
	return DialogBoxStyle.Render(dialogContent)
}

// Bubble Tea communication messages
type saveConfigMsg struct {
	servers []ServerProfile
}

type connectAttemptMsg struct {
	profile ServerProfile
}

type ServerStatus struct {
	Online      bool
	PlayerCount string
	Latency     time.Duration
	LastQuery   time.Time
}

type refreshServerStatusMsg struct {
	serverID string
	status   ServerStatus
}

func queryServerStatus(profile ServerProfile) tea.Cmd {
	return func() tea.Msg {
		client := NewRconClient(profile)
		start := time.Now()
		err := client.Connect()
		if err != nil {
			return refreshServerStatusMsg{
				serverID: profile.ID,
				status: ServerStatus{
					Online:      false,
					PlayerCount: "N/A",
					Latency:     0,
					LastQuery:   time.Now(),
				},
			}
		}
		defer client.Disconnect()
		
		playerCount := "0"
		if profile.GameType == "minecraft" {
			res, _, err := client.Execute("list")
			if err == nil {
				parts := strings.Split(res, " ")
				for idx, part := range parts {
					if part == "are" && idx+1 < len(parts) {
						playerCount = parts[idx+1]
						break
					}
				}
			}
		} else {
			res, _, err := client.Execute("status")
			if err == nil {
				lines := strings.Split(res, "\n")
				for _, line := range lines {
					if strings.Contains(line, "players :") {
						parts := strings.Split(line, " ")
						for idx, part := range parts {
							if part == ":" && idx+1 < len(parts) {
								playerCount = parts[idx+1]
								break
							}
						}
					}
				}
			}
		}
		
		if playerCount == "0" {
			playerCount = "Online"
		}
		
		return refreshServerStatusMsg{
			serverID: profile.ID,
			status: ServerStatus{
				Online:      true,
				PlayerCount: playerCount,
				Latency:     time.Since(start),
				LastQuery:   time.Now(),
			},
		}
	}
}

func truncate(s string, l int) string {
	if len(s) > l {
		return s[:l-3] + "..."
	}
	return s
}
