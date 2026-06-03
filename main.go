package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type TabIndex int

const (
	TabSessions TabIndex = iota
	TabConsole
	TabPlayers
	TabPresets
	TabMinecraft
	TabLlmSettings
	TabHelp
)

type MainModel struct {
	activeTab      TabIndex
	config         *Config
	client         *RconClient
	
	// Submodels
	sessionModel   SessionModel
	consoleModel   ConsoleModel
	playersModel   PlayersModel
	presetsModel   PresetsModel
	minecraftModel MinecraftModel
	wizardModel    WizardModel
	llmSettingsModel LlmSettingsModel

	// Window dimensions
	width  int
	height int

	// Application state
	showWizard bool
	connErr    string
	connMsg    string
	lastTick   time.Time
}

func initialModel() MainModel {
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Printf("Error loading config: %v\n", err)
		os.Exit(1)
	}

	showWizard := !cfg.SetupDone

	return MainModel{
		activeTab:      TabSessions,
		config:         cfg,
		showWizard:     showWizard,
		wizardModel:    NewWizardModel(),
		sessionModel:   NewSessionModel(cfg.Servers),
		consoleModel:   NewConsoleModel(),
		playersModel:   NewPlayersModel(),
		presetsModel:   NewPresetsModel(cfg.Presets),
		minecraftModel: NewMinecraftModel(),
		llmSettingsModel: NewLlmSettingsModel(),
	}
}

func (m MainModel) Init() tea.Cmd {
	var cmds []tea.Cmd
	cmds = append(cmds, tea.EnterAltScreen, tick())
	if m.config != nil {
		for _, s := range m.config.Servers {
			cmds = append(cmds, queryServerStatus(s))
		}
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

type tickMsg time.Time

func (m MainModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	var cmds []tea.Cmd

	// Setup Wizard Interceptor
	if m.showWizard {
		switch msg := msg.(type) {
		case wizardCompleteMsg:
			m.config.LlmProvider = msg.provider
			m.config.ApiKey = msg.apiKey
			m.config.BaseUrl = msg.baseUrl
			m.config.Model = msg.model
			m.config.SetupDone = true
			_ = SaveConfig(m.config)
			m.showWizard = false
			m.consoleModel.AddLine("sys", fmt.Sprintf("Setup wizard completed! AI Copilot configured to: %s", msg.provider), m.config)
			return m, nil
		case tea.WindowSizeMsg:
			m.width = msg.Width
			m.height = msg.Height
			return m, nil
		default:
			m.wizardModel, cmd = m.wizardModel.Update(msg)
			return m, cmd
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		// Re-initialize console viewport size
		m.consoleModel.viewport.Width = m.width - 4
		m.consoleModel.viewport.Height = m.height - 8
		return m, nil

	case tickMsg:
		m.lastTick = time.Time(msg)
		if m.client != nil && m.client.State() == StateConnected {
			// Periodically refresh players (both for players monitor and console autocomplete)
			cmds = append(cmds, m.playersModel.Refresh(m.client))

			if m.activeTab == TabMinecraft {
				cmds = append(cmds, m.minecraftModel.Refresh(m.client))
			}
			// Run a lightweight command to update latency
			client := m.client
			cmds = append(cmds, func() tea.Msg {
				cmdText := "ping"
				if client.profile.GameType == "source" {
					cmdText = "status"
				}
				_, _, _ = client.Execute(cmdText)
				return latencyUpdateMsg{}
			})
		}
		cmds = append(cmds, tick())

	case latencyUpdateMsg:
		// Client updated its latency in background, trigger view redraw
		return m, nil

	case tea.KeyMsg:
		// Global keybindings
		switch msg.String() {
		case "ctrl+c", Keys.Quit:
			if m.client != nil {
				m.client.Disconnect()
			}
			return m, tea.Quit
		case Keys.TabNext:
			// Intercept Tab key in Console if suggestions are active
			if m.activeTab == TabConsole && len(m.consoleModel.suggestions) > 0 {
				break
			}
			// Disallow tab navigation while editing or filling modals
			if !m.sessionModel.isEditing && !m.presetsModel.isEditing && m.presetsModel.paramPlaceholder == "" && m.playersModel.activeAction == "" && !m.consoleModel.isSearching && m.minecraftModel.activeEditRule == nil {
				m.activeTab++
				// Skip TabMinecraft if not connected to Minecraft
				// Skip TabMinecraft if not connected to Minecraft
				if m.activeTab == TabMinecraft && (m.client == nil || m.client.profile.GameType != "minecraft") {
					m.activeTab++
				}
				if m.activeTab > TabHelp {
					m.activeTab = TabSessions
				}
				// Force player list refresh when entering the player tab
				if m.activeTab == TabPlayers && m.client != nil && m.client.State() == StateConnected {
					cmds = append(cmds, m.playersModel.Refresh(m.client))
				}
				// Force gamerules refresh when entering Minecraft tab
				if m.activeTab == TabMinecraft && m.client != nil && m.client.State() == StateConnected {
					cmds = append(cmds, m.minecraftModel.Refresh(m.client))
				}
				// Init LLM Settings form when entering LLM Settings tab
				if m.activeTab == TabLlmSettings {
					m.llmSettingsModel = m.llmSettingsModel.InitFromConfig(m.config)
				}
			}
		case "1", "2", "3", "4", "5", "6", "7":
			if !m.sessionModel.isEditing && !m.presetsModel.isEditing {
				keyVal := msg.String()
				var targetTab TabIndex = -1
				
				isMc := m.client != nil && m.client.profile.GameType == "minecraft"
				switch keyVal {
				case "1": targetTab = TabSessions
				case "2": targetTab = TabConsole
				case "3": targetTab = TabPlayers
				case "4": targetTab = TabPresets
				case "5":
					if isMc {
						targetTab = TabMinecraft
					} else {
						targetTab = TabLlmSettings
					}
				case "6":
					if isMc {
						targetTab = TabLlmSettings
					} else {
						targetTab = TabHelp
					}
				case "7":
					if isMc {
						targetTab = TabHelp
					}
				}
				
				if targetTab != -1 {
					m.activeTab = targetTab
					if m.activeTab == TabPlayers && m.client != nil && m.client.State() == StateConnected {
						cmds = append(cmds, m.playersModel.Refresh(m.client))
					} else if m.activeTab == TabMinecraft && m.client != nil && m.client.State() == StateConnected {
						cmds = append(cmds, m.minecraftModel.Refresh(m.client))
					} else if m.activeTab == TabLlmSettings {
						m.llmSettingsModel = m.llmSettingsModel.InitFromConfig(m.config)
					}
				}
			}
		}

	// Session configuration updates
	case saveConfigMsg:
		m.config.Servers = msg.servers
		m.sessionModel.servers = msg.servers
		_ = SaveConfig(m.config)
		return m, nil

	// Command presets config updates
	case savePresetsMsg:
		m.config.Presets = msg.presets
		m.presetsModel.presets = msg.presets
		_ = SaveConfig(m.config)
		return m, nil

	// LLM config updates
	case saveLlmSettingsMsg:
		m.config.LlmProvider = msg.provider
		m.config.ApiKey = msg.apiKey
		m.config.BaseUrl = msg.baseUrl
		m.config.Model = msg.model
		m.config.EnableMinecraftRegistry = msg.registry
		_ = SaveConfig(m.config)
		m.llmSettingsModel.statusMsg = "Settings saved successfully to config.yaml!"
		return m, nil

	// Connection process
	case connectAttemptMsg:
		m.connErr = ""
		m.connMsg = fmt.Sprintf("Connecting to %s...", msg.profile.Name)
		if m.client != nil {
			m.client.Disconnect()
		}
		m.client = NewRconClient(msg.profile)
		
		// Run connection in background
		client := m.client
		connectCmd := func() tea.Msg {
			err := client.Connect()
			return connectResultMsg{err: err}
		}
		cmds = append(cmds, connectCmd)
		return m, tea.Batch(cmds...)

	case connectResultMsg:
		m.connMsg = ""
		if msg.err != nil {
			m.connErr = fmt.Sprintf("Connection failed: %v", msg.err)
			m.consoleModel.AddLine("err", fmt.Sprintf("Failed connection to %s: %s", m.client.profile.Name, msg.err), m.config)
		} else {
			m.connErr = ""
			m.activeTab = TabConsole
			m.consoleModel.Clear()
			m.consoleModel.AddLine("sys", fmt.Sprintf("Successfully connected to RCON server: %s (%s)", m.client.profile.Name, m.client.Address()), m.config)
			
			// Refresh players immediately
			cmds = append(cmds, m.playersModel.Refresh(m.client))

			if m.client.profile.GameType == "minecraft" {
				client := m.client
				checkVersionCmd := func() tea.Msg {
					res, _, err := client.Execute("version")
					if err == nil && !strings.Contains(strings.ToLower(res), "unknown") && !strings.Contains(strings.ToLower(res), "incomplete") {
						return versionCheckMsg{version: ParseMinecraftVersion(res)}
					}
					res, _, err = client.Execute("about")
					if err == nil && !strings.Contains(strings.ToLower(res), "unknown") && !strings.Contains(strings.ToLower(res), "incomplete") {
						return versionCheckMsg{version: ParseMinecraftVersion(res)}
					}
					return versionCheckMsg{version: "Minecraft Server"}
				}
				cmds = append(cmds, checkVersionCmd)
			}
		}
		return m, tea.Batch(cmds...)

	case versionCheckMsg:
		if m.client != nil {
			m.client.SetVersion(msg.version)
			m.consoleModel.AddLine("sys", fmt.Sprintf("Detected game version: %s", msg.version), m.config)
		}
		return m, nil

	case playerRefreshResponseMsg:
		m.playersModel, cmd = m.playersModel.Update(msg, m.client)
		cmds = append(cmds, cmd)

		var names []string
		for _, p := range m.playersModel.players {
			names = append(names, p.Name)
		}
		m.consoleModel.onlinePlayers = names
		return m, tea.Batch(cmds...)

	// Console execution result
	case executeCommandResponseMsg:
		m.consoleModel.executing = false
		if msg.err != nil {
			m.consoleModel.AddLine("err", fmt.Sprintf("Command failed: %v", msg.err), m.config)
		} else {
			// clean Minecraft colors or trailing spaces if any
			output := strings.TrimSpace(msg.output)
			if output == "" {
				output = "(Server returned empty response)"
			}
			m.consoleModel.AddLine("res", output, m.config)
		}
		
	// Preset command runs
	case runPresetCommandMsg:
		m.activeTab = TabConsole
		m.consoleModel.AddLine("cmd", msg.command, m.config)
		m.consoleModel.executing = true
		client := m.client
		cmds = append(cmds, func() tea.Msg {
			res, elapsed, err := client.Execute(msg.command)
			return executeCommandResponseMsg{
				command: msg.command,
				output:  res,
				elapsed: elapsed,
				err:     err,
			}
		})
	}

	// Route events to child models. Keep keyboard key events isolated to the active tab only,
	// but allow background updates (ticks, refreshes) to propagate to all views.
	_, isKeyMsg := msg.(tea.KeyMsg)

	if !isKeyMsg || m.activeTab == TabSessions {
		m.sessionModel, cmd = m.sessionModel.Update(msg)
		cmds = append(cmds, cmd)
	}

	if !isKeyMsg || m.activeTab == TabConsole {
		m.consoleModel, cmd = m.consoleModel.Update(msg, m.client, m.config)
		cmds = append(cmds, cmd)
	}

	if !isKeyMsg || m.activeTab == TabPlayers {
		m.playersModel, cmd = m.playersModel.Update(msg, m.client)
		cmds = append(cmds, cmd)
	}

	if !isKeyMsg || m.activeTab == TabPresets {
		m.presetsModel, cmd = m.presetsModel.Update(msg, m.client)
		cmds = append(cmds, cmd)
	}

	if !isKeyMsg || m.activeTab == TabMinecraft {
		m.minecraftModel, cmd = m.minecraftModel.Update(msg, m.client)
		cmds = append(cmds, cmd)
	}

	if !isKeyMsg || m.activeTab == TabLlmSettings {
		m.llmSettingsModel, cmd = m.llmSettingsModel.Update(msg, m.config)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m MainModel) View() string {
	if m.showWizard {
		return AppContainer.Render(m.wizardModel.View(m.width))
	}

	if m.width == 0 || m.height == 0 {
		return "Initializing components..."
	}

	var s strings.Builder

	// 1. Header Banner
	s.WriteString(HeaderStyle.Render("⚡ JaRCON: JUST ANOTHER RCON CLIENT ⚡"))
	s.WriteString("\n")

	// 2. Tabs
	var tabs []string
	var tabIndices []TabIndex
	
	tabs = []string{"1. Sessions", "2. Console", "3. Players", "4. Presets"}
	tabIndices = []TabIndex{TabSessions, TabConsole, TabPlayers, TabPresets}
	
	if m.client != nil && m.client.profile.GameType == "minecraft" {
		tabs = append(tabs, "5. Minecraft")
		tabIndices = append(tabIndices, TabMinecraft)
	}
	
	tabs = append(tabs, fmt.Sprintf("%d. Co-Pilot", len(tabs)+1))
	tabIndices = append(tabIndices, TabLlmSettings)
	
	tabs = append(tabs, fmt.Sprintf("%d. Help & Stats", len(tabs)+1))
	tabIndices = append(tabIndices, TabHelp)

	var tabLine []string
	for i, t := range tabs {
		if tabIndices[i] == m.activeTab {
			tabLine = append(tabLine, ActiveTabStyle.Render(t))
		} else {
			tabLine = append(tabLine, InactiveTabStyle.Render(t))
		}
	}
	
	rowTabs := lipgloss.JoinHorizontal(lipgloss.Top, tabLine...)
	gapWidth := m.width - lipgloss.Width(rowTabs) - 1
	if gapWidth < 0 {
		gapWidth = 0
	}
	gap := TabGapStyle.Render(strings.Repeat("─", gapWidth))
	s.WriteString(lipgloss.JoinHorizontal(lipgloss.Bottom, rowTabs, gap) + "\n\n")

	// 3. Tab contents
	var content string
	switch m.activeTab {
	case TabSessions:
		content = m.sessionModel.View(m.width)
	case TabConsole:
		content = m.consoleModel.View(m.width, m.height)
	case TabPlayers:
		gameType := ""
		if m.client != nil {
			gameType = m.client.profile.GameType
		}
		content = m.playersModel.View(m.width, gameType)
	case TabPresets:
		content = m.presetsModel.View(m.width)
	case TabMinecraft:
		content = m.minecraftModel.View(m.width)
	case TabLlmSettings:
		content = m.llmSettingsModel.View(m.width)
	case TabHelp:
		content = m.renderHelpView()
	}

	// Draw current connection logs in session or standard views if any
	if m.connMsg != "" {
		content = DialogBoxStyle.Render(fmt.Sprintf("%s\n\n%s", SuccessText.Render(m.connMsg), MutedText.Render("Please wait while dialing...")))
	} else if m.connErr != "" && m.activeTab == TabSessions {
		content = content + "\n\n" + DangerText.Render(m.connErr)
	}

	// Wrap inside panel border
	s.WriteString(content + "\n")

	// Fill vertical space
	lines := strings.Count(s.String(), "\n")
	needed := m.height - lines - 3
	if needed > 0 {
		s.WriteString(strings.Repeat("\n", needed))
	}

	// 4. Status Bar (Fixed at bottom)
	s.WriteString(m.renderStatusBar())

	return AppContainer.Render(s.String())
}

func (m MainModel) renderHelpView() string {
	var s strings.Builder
	s.WriteString(TitleStyle.Render("Application Manual & System Stats"))
	s.WriteString("\n")
	s.WriteString(SubtitleStyle.Render("Documentation for shortcuts, keybindings, and troubleshooting."))
	s.WriteString("\n\n")

	s.WriteString(PrimaryAccentText("Global Shortcuts:") + "\n")
	s.WriteString("  [Tab]            Cycle through tabs sequentially\n")
	s.WriteString("  [1] - [6]        Quick jump to tabs (1-6 depending on game protocol)\n")
	s.WriteString("  [Ctrl+C] or [q]  Safely exit application\n\n")

	s.WriteString(PrimaryAccentText("Console Tab Shortcuts:") + "\n")
	s.WriteString("  [Enter]          Execute typed RCON command\n")
	s.WriteString("  [↑] / [↓]        Traverse command history list\n")
	s.WriteString("  [Ctrl+L]         Clear screen scrollback log\n")
	s.WriteString("  [Ctrl+S]         Export screen session logs to file\n")
	s.WriteString("  [Ctrl+T]         Toggle auto-scroll lock status\n")
	s.WriteString("  [Ctrl+F]         Enter log search/filter input\n\n")

	s.WriteString(PrimaryAccentText("Player Administration Shortcuts:") + "\n")
	s.WriteString("  [r]              Force player monitor table refresh\n")
	s.WriteString("  [k]              Kick selected player from server\n")
	s.WriteString("  [b]              Ban selected player with custom duration\n")
	s.WriteString("  [p]              Send direct PM (private message) to player\n")
	s.WriteString("  [o] / [O]        Op / De-op selected player (Minecraft only)\n\n")

	if m.client != nil && m.client.profile.GameType == "minecraft" {
		s.WriteString(PrimaryAccentText("Minecraft Admin Tab Shortcuts:") + "\n")
		s.WriteString("  [Enter]          Toggle selected gamerule boolean or edit integer\n")
		s.WriteString("  [s]              Force save world chunks immediately (save-all)\n")
		s.WriteString("  [w]              Toggle active whitelist state (whitelist on/off)\n")
		s.WriteString("  [l]              Force reload whitelist from file (whitelist reload)\n")
		s.WriteString("  [x]              Gracefully stop Minecraft server (stop)\n\n")
	}

	s.WriteString(PrimaryAccentText("Connection Status:") + "\n")
	if m.client == nil {
		s.WriteString("  Status: " + DangerText.Render("Not Connected") + "\n")
	} else {
		gameLabel := "Source RCON"
		if m.client.profile.GameType == "minecraft" {
			gameLabel = "Minecraft RCON"
		}
		s.WriteString(fmt.Sprintf("  Server Name: %s\n", SuccessText.Render(m.client.profile.Name)))
		s.WriteString(fmt.Sprintf("  Endpoint:    %s\n", m.client.Address()))
		s.WriteString(fmt.Sprintf("  Latency:     %s\n", SuccessText.Render(m.client.Latency().String())))
		s.WriteString(fmt.Sprintf("  Protocol:    %s\n", gameLabel))
		s.WriteString(fmt.Sprintf("  State:       %s\n", m.client.State().String()))
	}

	return s.String()
}

func (m MainModel) renderStatusBar() string {
	// Status components
	var status string
	var serverInfo string
	var latency string

	if m.client == nil {
		status = StatusLabelStyle.Render("OFFLINE")
		serverInfo = StatusValStyle.Render("No active session")
		latency = StatusValStyle.Render("N/A")
	} else {
		state := m.client.State()
		switch state {
		case StateConnected:
			status = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(ColorSuccess).Bold(true).Padding(0, 1).Render("ONLINE")
			serverInfo = StatusValStyle.Render(m.client.profile.Name + " (" + m.client.Address() + ")")
			
			lat := m.client.Latency()
			latencyColor := ColorSuccess
			if lat > 150*time.Millisecond {
				latencyColor = ColorWarning
			} else if lat > 300*time.Millisecond {
				latencyColor = ColorDanger
			}
			latency = lipgloss.NewStyle().Foreground(latencyColor).Background(ColorBgLight).Padding(0, 1).Render(lat.String())
		case StateConnecting:
			status = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(ColorWarning).Bold(true).Padding(0, 1).Render("DIALING")
			serverInfo = StatusValStyle.Render("Connecting to " + m.client.profile.Name)
			latency = StatusValStyle.Render("...")
		default:
			status = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(ColorDanger).Bold(true).Padding(0, 1).Render("ERROR")
			serverInfo = StatusValStyle.Render("Connection failed")
			latency = StatusValStyle.Render("ERR")
		}
	}

	help := lipgloss.NewStyle().Foreground(ColorMuted).Render(" [Tab] Cycle Tabs | [q] Quit ")

	// Join status bar components
	bar := lipgloss.JoinHorizontal(lipgloss.Left, status, serverInfo, latency)
	
	// Push help text to the right
	spaceCount := m.width - lipgloss.Width(bar) - lipgloss.Width(help)
	if spaceCount < 0 {
		spaceCount = 0
	}
	spaces := strings.Repeat(" ", spaceCount)

	return lipgloss.JoinHorizontal(lipgloss.Left, bar, spaces, help)
}

// Background event messages
type connectResultMsg struct {
	err error
}

type latencyUpdateMsg struct{}

type versionCheckMsg struct {
	version string
}

func main() {
	p := tea.NewProgram(initialModel())
	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v", err)
		os.Exit(1)
	}
}
