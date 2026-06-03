package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type ConsoleLine struct {
	Timestamp time.Time
	Type      string // "cmd" or "res" or "sys" or "err"
	Content   string
}

type ConsoleModel struct {
	lines         []ConsoleLine
	viewport      viewport.Model
	input         textinput.Model
	history       []string
	historyIdx    int
	tempInput     string // Saved input before traversing history
	autoScroll    bool
	executing     bool
	searchQuery   string
	isSearching   bool
	searchInput   textinput.Model
	suggestions   []string
	suggestionIdx int
	onlinePlayers []string
	llmMode       bool
	spinner       spinner.Model
	llmHistory    []LlmHistoryMessage
	exportModalOpen bool
	exportFormat    int // 0: TXT, 1: JSON, 2: CSV
	exportFilter    textinput.Model
	exportTimeRange int // 0: All, 1: Last 5 mins, 2: Last 15 mins, 3: Last 1 hour
	exportFocusIdx  int // 0: Format selection, 1: Filter input, 2: Time range, 3: Export button, 4: Cancel button
	diffModeActive    bool
	diffSelectionStep int // 0: Select A, 1: Select B, 2: View Diff
	diffSelectedAIdx  int
	diffSelectedBIdx  int
	diffRecordList    []ExecutedCommandRecord
	diffViewport      viewport.Model
	diffSelectedIndex int
}

func NewConsoleModel() ConsoleModel {
	input := textinput.New()
	input.Placeholder = "Type RCON command or '/yolo' for LLM Co-Pilot..."
	input.Focus()
	input.CharLimit = 256

	searchInput := textinput.New()
	searchInput.Placeholder = "Search logs..."
	searchInput.CharLimit = 64

	vp := viewport.New(80, 20)
	vp.SetContent("Not connected to a server. Select a session to connect. Type '/yolo' once connected to talk in natural language.")

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205")) // pink/accent

	exportFilter := textinput.New()
	exportFilter.Placeholder = "Regex filter (optional)..."
	exportFilter.CharLimit = 64

	diffVp := viewport.New(80, 20)

	return ConsoleModel{
		viewport:        vp,
		input:           input,
		history:         []string{},
		historyIdx:      -1,
		autoScroll:      true,
		searchInput:     searchInput,
		suggestionIdx:   -1,
		llmMode:         false,
		spinner:         s,
		exportFilter:    exportFilter,
		exportFormat:    0,
		exportTimeRange: 0,
		exportFocusIdx:  0,
		diffViewport:    diffVp,
	}
}

func (m *ConsoleModel) AddLine(lineType, content string, cfg *Config) {
	m.lines = append(m.lines, ConsoleLine{
		Timestamp: time.Now(),
		Type:      lineType,
		Content:   content,
	})
	m.updateViewport()
	triggerNotification(content, cfg)
}

func triggerNotification(content string, cfg *Config) {
	if cfg == nil {
		return
	}
	keywords := cfg.NotificationKeywords
	if len(keywords) == 0 {
		keywords = []string{"banned", "kicked", "warning", "error", "failed"}
	}
	
	contentLower := strings.ToLower(content)
	matched := false
	for _, kw := range keywords {
		if strings.Contains(contentLower, strings.ToLower(kw)) {
			matched = true
			break
		}
	}
	
	if !matched {
		return
	}
	
	go func() {
		_, err := exec.LookPath("notify-send")
		if err == nil {
			cmd := exec.Command("notify-send", "RCON Alert", content)
			_ = cmd.Run()
		} else {
			// Fallback terminal bell
			fmt.Print("\a")
		}
	}()
}

func (m *ConsoleModel) updateViewport() {
	var s strings.Builder
	for _, l := range m.lines {
		// If searching, filter lines
		if m.searchQuery != "" {
			if !strings.Contains(strings.ToLower(l.Content), strings.ToLower(m.searchQuery)) {
				continue
			}
		}

		timeStr := MutedText.Render(l.Timestamp.Format("[15:04:05]"))
		switch l.Type {
		case "cmd":
			s.WriteString(fmt.Sprintf("%s %s %s\n", timeStr, PrimaryAccentText(">"), PrimaryText.Render(l.Content)))
		case "res":
			spans := ParseColorCodes(l.Content)
			var parsedLine strings.Builder
			for _, span := range spans {
				style := lipgloss.NewStyle()
				if span.Color != "" {
					style = style.Foreground(lipgloss.Color(span.Color))
				}
				if span.Bold {
					style = style.Bold(true)
				}
				if span.Italic {
					style = style.Italic(true)
				}
				parsedLine.WriteString(style.Render(span.Text))
			}
			s.WriteString(fmt.Sprintf("%s\n", parsedLine.String()))
		case "sys":
			s.WriteString(fmt.Sprintf("%s %s %s\n", timeStr, SuccessText.Render("[SYS]"), SuccessText.Render(l.Content)))
		case "err":
			s.WriteString(fmt.Sprintf("%s %s %s\n", timeStr, DangerText.Render("[ERR]"), DangerText.Render(l.Content)))
		}
	}
	m.viewport.SetContent(s.String())
	if m.autoScroll {
		m.viewport.GotoBottom()
	}
}

func (m *ConsoleModel) Clear() {
	m.lines = nil
	m.updateViewport()
}

func (m *ConsoleModel) ExportLogs() string {
	if len(m.lines) == 0 {
		return "No logs to export."
	}
	
	filename := fmt.Sprintf("rcon_session_%d.log", time.Now().Unix())
	var s strings.Builder
	for _, l := range m.lines {
		s.WriteString(fmt.Sprintf("[%s] [%s] %s\n", l.Timestamp.Format("2006-01-02 15:04:05"), l.Type, l.Content))
	}
	
	err := os.WriteFile(filename, []byte(s.String()), 0644)
	if err != nil {
		return fmt.Sprintf("Failed to export logs: %s", err)
	}
	return fmt.Sprintf("Logs exported to %s", filename)
}

func (m *ConsoleModel) ExportLogsAdvanced(format int, regexPattern string, timeRange int) string {
	if len(m.lines) == 0 {
		return "No logs to export."
	}

	var filterRx *regexp.Regexp
	if regexPattern != "" {
		rx, err := regexp.Compile(regexPattern)
		if err != nil {
			return fmt.Sprintf("Invalid regex pattern: %s", err)
		}
		filterRx = rx
	}

	var cutoff time.Time
	now := time.Now()
	switch timeRange {
	case 1: // Last 5 mins
		cutoff = now.Add(-5 * time.Minute)
	case 2: // Last 15 mins
		cutoff = now.Add(-15 * time.Minute)
	case 3: // Last 1 hour
		cutoff = now.Add(-1 * time.Hour)
	}

	var filtered []ConsoleLine
	for _, l := range m.lines {
		if !cutoff.IsZero() && l.Timestamp.Before(cutoff) {
			continue
		}
		if filterRx != nil && !filterRx.MatchString(l.Content) {
			continue
		}
		filtered = append(filtered, l)
	}

	if len(filtered) == 0 {
		return "No logs matched the export criteria."
	}

	ext := "txt"
	switch format {
	case 1:
		ext = "json"
	case 2:
		ext = "csv"
	}

	filename := fmt.Sprintf("rcon_session_%d.%s", now.Unix(), ext)
	var outputBytes []byte
	var err error

	switch format {
	case 1: // JSON
		type jsonLine struct {
			Timestamp string `json:"timestamp"`
			Type      string `json:"type"`
			Content   string `json:"content"`
		}
		var list []jsonLine
		for _, l := range filtered {
			list = append(list, jsonLine{
				Timestamp: l.Timestamp.Format("2006-01-02 15:04:05"),
				Type:      l.Type,
				Content:   l.Content,
			})
		}
		outputBytes, err = json.MarshalIndent(list, "", "  ")
	case 2: // CSV
		var s strings.Builder
		s.WriteString("Timestamp,Type,Content\n")
		for _, l := range filtered {
			escapedContent := strings.ReplaceAll(l.Content, "\"", "\"\"")
			if strings.ContainsAny(escapedContent, ",\"\n\r") {
				escapedContent = "\"" + escapedContent + "\""
			}
			s.WriteString(fmt.Sprintf("%s,%s,%s\n", l.Timestamp.Format("2006-01-02 15:04:05"), l.Type, escapedContent))
		}
		outputBytes = []byte(s.String())
	default: // TXT (Default)
		var s strings.Builder
		for _, l := range filtered {
			s.WriteString(fmt.Sprintf("[%s] [%s] %s\n", l.Timestamp.Format("2006-01-02 15:04:05"), l.Type, l.Content))
		}
		outputBytes = []byte(s.String())
	}

	if err != nil {
		return fmt.Sprintf("Failed to format logs: %s", err)
	}

	err = os.WriteFile(filename, outputBytes, 0644)
	if err != nil {
		return fmt.Sprintf("Failed to export logs: %s", err)
	}
	return fmt.Sprintf("Logs exported to %s", filename)
}

func (m *ConsoleModel) getExecutedCommands() []ExecutedCommandRecord {
	var records []ExecutedCommandRecord
	var lastCmd string
	var lastCmdTime time.Time
	for _, l := range m.lines {
		if l.Type == "cmd" {
			lastCmd = l.Content
			lastCmdTime = l.Timestamp
		} else if l.Type == "res" && lastCmd != "" {
			records = append(records, ExecutedCommandRecord{
				Command:  lastCmd,
				Response: l.Content,
				Time:     lastCmdTime,
			})
			lastCmd = ""
		}
	}
	return records
}

func (m ConsoleModel) Update(msg tea.Msg, client *RconClient, cfg *Config) (ConsoleModel, tea.Cmd) {
	var cmd tea.Cmd
	var cmds []tea.Cmd

	if m.diffModeActive {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "esc", "q":
				if m.diffSelectionStep > 0 {
					m.diffSelectionStep--
				} else {
					m.diffModeActive = false
					m.input.Focus()
				}
				return m, nil
			case "up":
				if m.diffSelectionStep == 2 {
					m.diffViewport.LineUp(1)
				} else {
					if m.diffSelectedIndex > 0 {
						m.diffSelectedIndex--
					}
				}
				return m, nil
			case "down":
				if m.diffSelectionStep == 2 {
					m.diffViewport.LineDown(1)
				} else {
					if m.diffSelectedIndex < len(m.diffRecordList)-1 {
						m.diffSelectedIndex++
					}
				}
				return m, nil
			case "pgup":
				if m.diffSelectionStep == 2 {
					m.diffViewport.HalfPageUp()
				}
				return m, nil
			case "pgdn":
				if m.diffSelectionStep == 2 {
					m.diffViewport.HalfPageDown()
				}
				return m, nil
			case "enter":
				if m.diffSelectionStep == 0 {
					if len(m.diffRecordList) > 0 {
						m.diffSelectedAIdx = m.diffSelectedIndex
						m.diffSelectionStep = 1
						m.diffSelectedIndex = 0
					}
				} else if m.diffSelectionStep == 1 {
					if len(m.diffRecordList) > 0 {
						m.diffSelectedBIdx = m.diffSelectedIndex
						m.diffSelectionStep = 2
						
						// Compute Diff
						recordA := m.diffRecordList[m.diffSelectedAIdx]
						recordB := m.diffRecordList[m.diffSelectedBIdx]
						diffLines := computeDiff(recordA.Response, recordB.Response)
						
						var s strings.Builder
						s.WriteString(TitleStyle.Render("🔍 CONSOLE OUTPUT DIFFERENCE VIEW") + "\n")
						s.WriteString(MutedText.Render(fmt.Sprintf("A (Red -):   %s (%s)", recordA.Command, recordA.Time.Format("15:04:05"))) + "\n")
						s.WriteString(MutedText.Render(fmt.Sprintf("B (Green +): %s (%s)", recordB.Command, recordB.Time.Format("15:04:05"))) + "\n\n")
						
						for _, dl := range diffLines {
							switch dl.Type {
							case '-':
								s.WriteString(DangerText.Render("- "+dl.Content) + "\n")
							case '+':
								s.WriteString(SuccessText.Render("+ "+dl.Content) + "\n")
							default:
								s.WriteString("  " + dl.Content + "\n")
							}
						}
						m.diffViewport.SetContent(s.String())
					}
				}
				return m, nil
			}
		}
		return m, nil
	}

	if m.exportModalOpen {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "esc", "q":
				m.exportModalOpen = false
				m.input.Focus()
				return m, nil
			case "up", "shift+tab":
				m.exportFocusIdx = (m.exportFocusIdx - 1 + 5) % 5
				if m.exportFocusIdx == 1 {
					m.exportFilter.Focus()
				} else {
					m.exportFilter.Blur()
				}
				return m, nil
			case "down", "tab":
				m.exportFocusIdx = (m.exportFocusIdx + 1) % 5
				if m.exportFocusIdx == 1 {
					m.exportFilter.Focus()
				} else {
					m.exportFilter.Blur()
				}
				return m, nil
			case "left":
				if m.exportFocusIdx == 0 {
					m.exportFormat = (m.exportFormat - 1 + 3) % 3
				} else if m.exportFocusIdx == 2 {
					m.exportTimeRange = (m.exportTimeRange - 1 + 4) % 4
				}
				return m, nil
			case "right":
				if m.exportFocusIdx == 0 {
					m.exportFormat = (m.exportFormat + 1) % 3
				} else if m.exportFocusIdx == 2 {
					m.exportTimeRange = (m.exportTimeRange + 1) % 4
				}
				return m, nil
			case "enter":
				if m.exportFocusIdx == 1 {
					m.exportFocusIdx = 2
					m.exportFilter.Blur()
					return m, nil
				} else if m.exportFocusIdx == 3 {
					resStr := m.ExportLogsAdvanced(m.exportFormat, m.exportFilter.Value(), m.exportTimeRange)
					m.exportModalOpen = false
					m.input.Focus()
					m.AddLine("sys", resStr, cfg)
					return m, nil
				} else if m.exportFocusIdx == 4 {
					m.exportModalOpen = false
					m.input.Focus()
					return m, nil
				}
			}
		}

		if m.exportFocusIdx == 1 {
			m.exportFilter, cmd = m.exportFilter.Update(msg)
			return m, cmd
		}
		return m, nil
	}

	if m.isSearching {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "enter", "esc":
				m.isSearching = false
				m.searchQuery = m.searchInput.Value()
				m.updateViewport()
				m.input.Focus()
				return m, nil
			}
		}
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}

	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case executeCommandResponseMsg:
		m.executing = false
		return m, nil

	case llmResponseMsg:
		m.executing = false
		m.AddLine("sys", "AI Co-Pilot: "+msg.chat, cfg)
		m.llmHistory = append(m.llmHistory, LlmHistoryMessage{Role: "user", Content: msg.prompt})
		m.llmHistory = append(m.llmHistory, LlmHistoryMessage{Role: "assistant", Content: msg.chat})
		if len(m.llmHistory) > 20 {
			m.llmHistory = m.llmHistory[len(m.llmHistory)-20:]
		}
		if msg.command != "" && client != nil && client.State() == StateConnected {
			m.AddLine("sys", "AI executing RCON: "+msg.command, cfg)
			m.executing = true
			executeCmd := func() tea.Msg {
				res, elapsed, err := client.Execute(msg.command)
				return executeCommandResponseMsg{
					command: msg.command,
					output:  res,
					elapsed: elapsed,
					err:     err,
				}
			}
			return m, tea.Batch(executeCmd, m.spinner.Tick)
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "up":
			// Traverse command history
			if len(m.history) > 0 {
				if m.historyIdx == -1 {
					m.tempInput = m.input.Value()
					m.historyIdx = len(m.history) - 1
				} else if m.historyIdx > 0 {
					m.historyIdx--
				}
				m.input.SetValue(m.history[m.historyIdx])
				m.input.SetCursor(len(m.history[m.historyIdx]))
			}
		case "down":
			// Traverse command history downwards
			if m.historyIdx != -1 {
				if m.historyIdx < len(m.history)-1 {
					m.historyIdx++
					m.input.SetValue(m.history[m.historyIdx])
					m.input.SetCursor(len(m.history[m.historyIdx]))
				} else {
					m.historyIdx = -1
					m.input.SetValue(m.tempInput)
					m.input.SetCursor(len(m.tempInput))
				}
			}
		case "enter":
			val := strings.TrimSpace(m.input.Value())
			if val == "" {
				return m, nil
			}

			// Intercept '/yolo' command to toggle LLM mode
			if strings.EqualFold(val, "/yolo") {
				m.llmMode = !m.llmMode
				m.input.Reset()
				m.suggestionIdx = -1
				if m.llmMode {
					m.AddLine("sys", "LLM MODE ACTIVATED! Ask your AI Co-Pilot what to do in plain English. Type '/yolo' to exit.", cfg)
					m.input.Placeholder = "Ask AI Co-Pilot what to do..."
				} else {
					m.AddLine("sys", "LLM mode deactivated. Standard console restored.", cfg)
					m.input.Placeholder = "Type RCON command or '/yolo' for LLM Co-Pilot..."
				}
				return m, nil
			}

			// Add to history
			if len(m.history) == 0 || m.history[len(m.history)-1] != val {
				m.history = append(m.history, val)
			}
			m.historyIdx = -1
			m.input.Reset()
			m.suggestionIdx = -1

			if client == nil || client.State() != StateConnected {
				m.AddLine("err", "Cannot execute request: Not connected to an RCON server.", cfg)
				return m, nil
			}

			if m.llmMode {
				// LLM Prompt Mode
				m.AddLine("cmd", "[User Prompt] "+val, cfg)
				m.executing = true
				
				historyCopy := make([]LlmHistoryMessage, len(m.llmHistory))
				copy(historyCopy, m.llmHistory)
				
				queryCmd := func() tea.Msg {
					res := QueryLlm(val, client.profile.GameType, m.onlinePlayers, cfg, client, historyCopy)
					return llmResponseMsg{
						prompt:  val,
						chat:    res.Chat,
						command: res.Command,
					}
				}
				return m, tea.Batch(queryCmd, m.spinner.Tick)
			}

			// Standard Command Mode
			if client.profile.GameType == "minecraft" && len(m.suggestions) > 0 && m.suggestionIdx != -1 {
				sug := m.suggestions[m.suggestionIdx]
				val = strings.TrimSpace(CompleteCommand(m.input.Value(), sug))
			}

			m.AddLine("cmd", val, cfg)
			m.executing = true

			// Track command usage frequency
			cmdParts := strings.Split(strings.TrimLeft(val, "/"), " ")
			if len(cmdParts) > 0 && cmdParts[0] != "" {
				firstWord := strings.ToLower(cmdParts[0])
				if cfg != nil {
					if cfg.CommandFrequencies == nil {
						cfg.CommandFrequencies = make(map[string]int)
					}
					cfg.CommandFrequencies[firstWord]++
					_ = SaveConfig(cfg)
				}
			}

			cmdVal := val
			executeCmd := func() tea.Msg {
				res, elapsed, err := client.Execute(cmdVal)
				return executeCommandResponseMsg{
					command: cmdVal,
					output:  res,
					elapsed: elapsed,
					err:     err,
				}
			}
			return m, tea.Batch(executeCmd, m.spinner.Tick)

		case "tab":
			if client != nil && client.profile.GameType == "minecraft" && len(m.suggestions) > 0 && m.suggestionIdx != -1 {
				sug := m.suggestions[m.suggestionIdx]
				completed := CompleteCommand(m.input.Value(), sug)
				m.input.SetValue(completed)
				m.input.SetCursor(len(completed))
				m.suggestionIdx = -1
				return m, nil
			}
		case "right":
			if client != nil && client.profile.GameType == "minecraft" && len(m.suggestions) > 0 {
				m.suggestionIdx = (m.suggestionIdx + 1) % len(m.suggestions)
				return m, nil
			}
		case "left":
			if client != nil && client.profile.GameType == "minecraft" && len(m.suggestions) > 0 {
				m.suggestionIdx = (m.suggestionIdx - 1 + len(m.suggestions)) % len(m.suggestions)
				return m, nil
			}

		case Keys.ConsoleClear:
			m.Clear()
			m.AddLine("sys", "Console cleared.", cfg)
		case Keys.ConsoleExport:
			m.exportModalOpen = true
			m.exportFocusIdx = 0
			m.exportFilter.Reset()
			m.exportFilter.Blur()
			m.input.Blur()
			return m, nil
		case Keys.ConsoleSearch:
			m.isSearching = true
			m.searchInput.Focus()
			return m, nil
		case Keys.ConsoleAutoscroll: // Toggle autoscroll
			m.autoScroll = !m.autoScroll
			var state = "enabled"
			if !m.autoScroll {
				state = "disabled"
			}
			m.AddLine("sys", "Auto-scroll "+state, cfg)
		case "ctrl+d":
			m.diffRecordList = m.getExecutedCommands()
			m.diffModeActive = true
			m.diffSelectionStep = 0
			m.diffSelectedIndex = 0
			m.input.Blur()
			return m, nil
		}
	}

	// Update text input
	oldVal := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	cmds = append(cmds, cmd)

	if m.input.Value() != oldVal {
		m.suggestionIdx = -1
	}

	if client != nil && client.profile.GameType == "minecraft" && !m.isSearching && !m.llmMode {
		val := m.input.Value()
		sugs, _ := GetMinecraftSuggestions(val, m.onlinePlayers, cfg)
		m.suggestions = sugs
		if len(m.suggestions) > 0 {
			if m.suggestionIdx == -1 || m.suggestionIdx >= len(m.suggestions) {
				m.suggestionIdx = 0
			}
		} else {
			m.suggestionIdx = -1
		}
	} else {
		m.suggestions = nil
		m.suggestionIdx = -1
	}

	// Update viewport
	m.viewport, cmd = m.viewport.Update(msg)
	cmds = append(cmds, cmd)

	return m, tea.Batch(cmds...)
}

func (m ConsoleModel) View(width, height int) string {
	if m.diffModeActive {
		var s strings.Builder
		s.WriteString("\n")
		
		if m.diffSelectionStep == 0 {
			s.WriteString(TitleStyle.Render("🔍 DIFF VIEWER: SELECT FIRST COMMAND (A)") + "\n")
			s.WriteString(SubtitleStyle.Render("Use [↑/↓] to select the first RCON output for comparison, [Enter] to select, [Esc] to exit.") + "\n\n")
			
			if len(m.diffRecordList) == 0 {
				s.WriteString(MutedText.Render("  No executed RCON commands with responses found in scrollback.") + "\n")
				return DialogBoxStyle.Render(s.String())
			}
			
			for idx, rec := range m.diffRecordList {
				timeStr := rec.Time.Format("[15:04:05]")
				infoStr := fmt.Sprintf("%s %-20s", timeStr, rec.Command)
				if idx == m.diffSelectedIndex {
					s.WriteString(SelectedLineStyle.Render("➔ "+infoStr) + "\n")
				} else {
					s.WriteString("  " + MutedText.Render(infoStr) + "\n")
				}
			}
		} else if m.diffSelectionStep == 1 {
			s.WriteString(TitleStyle.Render("🔍 DIFF VIEWER: SELECT SECOND COMMAND (B)") + "\n")
			s.WriteString(SubtitleStyle.Render(fmt.Sprintf("Comparing against A: %s", m.diffRecordList[m.diffSelectedAIdx].Command)) + "\n")
			s.WriteString(SubtitleStyle.Render("Use [↑/↓] to select the second RCON output, [Enter] to select, [Esc] to go back.") + "\n\n")
			
			for idx, rec := range m.diffRecordList {
				timeStr := rec.Time.Format("[15:04:05]")
				infoStr := fmt.Sprintf("%s %-20s", timeStr, rec.Command)
				if idx == m.diffSelectedAIdx {
					infoStr += " (Selected A)"
				}
				
				if idx == m.diffSelectedIndex {
					s.WriteString(SelectedLineStyle.Render("➔ "+infoStr) + "\n")
				} else {
					if idx == m.diffSelectedAIdx {
						s.WriteString("  " + SuccessText.Render(infoStr) + "\n")
					} else {
						s.WriteString("  " + MutedText.Render(infoStr) + "\n")
					}
				}
			}
		} else if m.diffSelectionStep == 2 {
			m.diffViewport.Width = width - 4
			m.diffViewport.Height = height - 10
			
			s.WriteString(m.diffViewport.View() + "\n\n")
			s.WriteString(MutedText.Render("Use [↑/↓] to scroll, [Esc/q] to go back and select different commands."))
			return s.String()
		}
		
		return DialogBoxStyle.Render(s.String())
	}

	if m.exportModalOpen {
		var modal strings.Builder
		modal.WriteString("\n")
		
		formats := []string{"TXT (Plain Logs)", "JSON (Structured)", "CSV (Table)"}
		var formatLine strings.Builder
		for idx, fmtStr := range formats {
			if idx == m.exportFormat {
				if m.exportFocusIdx == 0 {
					formatLine.WriteString(lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true).Render(" 【 "+fmtStr+" 】 ") + " ")
				} else {
					formatLine.WriteString(lipgloss.NewStyle().Foreground(ColorSecondary).Render(" [ "+fmtStr+" ] ") + " ")
				}
			} else {
				formatLine.WriteString(MutedText.Render("   "+fmtStr+"   ") + " ")
			}
		}

		ranges := []string{"All History", "Last 5 Minutes", "Last 15 Minutes", "Last 1 Hour"}
		var rangeLine strings.Builder
		for idx, rangeStr := range ranges {
			if idx == m.exportTimeRange {
				if m.exportFocusIdx == 2 {
					rangeLine.WriteString(lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true).Render(" 【 "+rangeStr+" 】 ") + " ")
				} else {
					rangeLine.WriteString(lipgloss.NewStyle().Foreground(ColorSecondary).Render(" [ "+rangeStr+" ] ") + " ")
				}
			} else {
				rangeLine.WriteString(MutedText.Render("   "+rangeStr+"   ") + " ")
			}
		}

		exportBtn := ButtonStyle.Render("Export")
		if m.exportFocusIdx == 3 {
			exportBtn = ActiveButtonStyle.Render("Export")
		}
		cancelBtn := ButtonStyle.Render("Cancel")
		if m.exportFocusIdx == 4 {
			cancelBtn = ActiveDangerButtonStyle.Render("Cancel")
		}

		filterInputView := m.exportFilter.View()
		if m.exportFocusIdx == 1 {
			filterInputView = lipgloss.NewStyle().Foreground(ColorPrimary).Render("> ") + filterInputView
		} else {
			filterInputView = "  " + filterInputView
		}

		boxContent := lipgloss.JoinVertical(lipgloss.Left,
			TitleStyle.Render("📥 ADVANCED LOG EXPORT CONTROLS"),
			SubtitleStyle.Render("Select export format, filter results, and define time range scope."),
			"",
			PrimaryAccentText("1. Output Format:"),
			formatLine.String(),
			"",
			PrimaryAccentText("2. Regex Search Filter (Optional):"),
			filterInputView,
			"",
			PrimaryAccentText("3. Time Scope Range:"),
			rangeLine.String(),
			"",
			"",
			lipgloss.JoinHorizontal(lipgloss.Left, exportBtn, "   ", cancelBtn),
		)

		modal.WriteString(DialogBoxStyle.Render(boxContent) + "\n\n")
		modal.WriteString(MutedText.Render("Use [Tab] / [↑/↓] to cycle fields, [←/→] to select options, [Enter] to submit/select, [Esc/q] to cancel."))
		return modal.String()
	}

	// Fit viewport to screen dimensions
	m.viewport.Width = width - 4
	m.viewport.Height = height - 8 // Reserve room for header/tabs, input box, and footer

	var s strings.Builder

	// Top status header for console
	statusStr := "Auto-Scroll: [ON]"
	if !m.autoScroll {
		statusStr = "Auto-Scroll: [OFF]"
	}
	if m.searchQuery != "" {
		statusStr += fmt.Sprintf(" | Filter: \"%s\" (Ctrl+F to clear)", m.searchQuery)
	}

	s.WriteString(lipgloss.NewStyle().Foreground(ColorMuted).Render(statusStr) + "\n")
	s.WriteString(m.viewport.View() + "\n\n")

	// Render command/search inputs
	if m.isSearching {
		s.WriteString(lipgloss.NewStyle().Foreground(ColorWarning).Render("FILTER: ") + m.searchInput.View() + "\n")
	} else {
		if len(m.suggestions) > 0 && !m.llmMode {
			var sugRow strings.Builder
			sugRow.WriteString("  " + MutedText.Render("Suggestions: "))
			for i, sug := range m.suggestions {
				if i == m.suggestionIdx {
					sugRow.WriteString(lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true).Render("["+sug+"]") + "  ")
				} else {
					sugRow.WriteString(MutedText.Render(sug) + "  ")
				}
			}
			s.WriteString(sugRow.String() + "\n")
		}

		indicator := "RCON"
		promptColor := ColorPrimary
		if m.llmMode {
			indicator = "AI CO-PILOT"
			promptColor = ColorSecondary
		}
		
		promptStyle := lipgloss.NewStyle().Foreground(promptColor).Bold(true)
		ghostStyle := lipgloss.NewStyle().Foreground(ColorMuted).Italic(true)
		
		ghostText := ""
		if len(m.suggestions) > 0 && m.suggestionIdx != -1 && !m.llmMode {
			sug := m.suggestions[m.suggestionIdx]
			ghostText = GetGhostSuffix(m.input.Value(), sug)
		}
		
		indicatorText := indicator + " > "
		if m.executing {
			indicatorText = m.spinner.View() + " WORKING > "
		}
		
		s.WriteString(promptStyle.Render(indicatorText) + m.input.View() + ghostStyle.Render(ghostText) + "\n")
	}

	s.WriteString("\n")
	s.WriteString(MutedText.Render("Console: [Ctrl+L] Clear  [Ctrl+S] Export  [Ctrl+D] Diff Viewer  [Ctrl+T] AutoScroll  [Ctrl+F] Search  [PgUp/PgDn] Scroll"))
	
	return s.String()
}

type ExecutedCommandRecord struct {
	Command  string
	Response string
	Time     time.Time
}

type DiffLine struct {
	Type    rune // ' ', '-', '+'
	Content string
}

func computeDiff(a, b string) []DiffLine {
	linesA := strings.Split(a, "\n")
	linesB := strings.Split(b, "\n")

	n := len(linesA)
	m := len(linesB)

	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}

	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			if strings.TrimSpace(linesA[i-1]) == strings.TrimSpace(linesB[j-1]) {
				dp[i][j] = dp[i-1][j-1] + 1
			} else {
				dp[i][j] = maxDiff(dp[i-1][j], dp[i][j-1])
			}
		}
	}

	var diff []DiffLine
	i, j := n, m
	for i > 0 || j > 0 {
		if i > 0 && j > 0 && strings.TrimSpace(linesA[i-1]) == strings.TrimSpace(linesB[j-1]) {
			diff = append([]DiffLine{{Type: ' ', Content: linesA[i-1]}}, diff...)
			i--
			j--
		} else if j > 0 && (i == 0 || dp[i][j-1] >= dp[i-1][j]) {
			diff = append([]DiffLine{{Type: '+', Content: linesB[j-1]}}, diff...)
			j--
		} else if i > 0 && (j == 0 || dp[i-1][j] >= dp[i][j-1]) {
			diff = append([]DiffLine{{Type: '-', Content: linesA[i-1]}}, diff...)
			i--
		}
	}
	return diff
}

func maxDiff(x, y int) int {
	if x > y {
		return x
	}
	return y
}

// Helpers for styled console prefix
func PrimaryAccentText(s string) string {
	return lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true).Render(s)
}

type executeCommandResponseMsg struct {
	command string
	output  string
	elapsed time.Duration
	err     error
}

type llmResponseMsg struct {
	prompt  string
	chat    string
	command string
}
