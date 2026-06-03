package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type PresetFormIndex int

const (
	PresetFormName PresetFormIndex = iota
	PresetFormCmd
	PresetFormDesc
	PresetFormSubmit
	PresetFormCancel
)

type PresetsModel struct {
	presets       []CommandPreset
	selectedIndex int
	
	// Form editing state
	isEditing  bool
	editingIdx int // -1 if adding new
	inputs     []textinput.Model
	focusIndex PresetFormIndex
	err        string

	// Parameter filling state (e.g. say {message})
	fillingCommand   string
	paramPlaceholder string
	paramInput       textinput.Model
}

func NewPresetsModel(presets []CommandPreset) PresetsModel {
	inputs := make([]textinput.Model, 3)
	for i := range inputs {
		inputs[i] = textinput.New()
		inputs[i].CharLimit = 128
	}
	inputs[PresetFormName].Placeholder = "Preset Name (e.g., Broadcast)"
	inputs[PresetFormCmd].Placeholder = "Command Template (e.g., say {message})"
	inputs[PresetFormDesc].Placeholder = "Short Description (optional)"

	paramInput := textinput.New()
	paramInput.CharLimit = 128
	paramInput.Focus()

	return PresetsModel{
		presets:       presets,
		selectedIndex: 0,
		inputs:         inputs,
		focusIndex:     PresetFormName,
		paramInput:     paramInput,
	}
}

func (m *PresetsModel) resetForm() {
	for i := range m.inputs {
		m.inputs[i].Reset()
		m.inputs[i].Blur()
	}
	m.focusIndex = PresetFormName
	m.inputs[PresetFormName].Focus()
	m.isEditing = false
	m.editingIdx = -1
	m.err = ""
}

func (m *PresetsModel) setupEdit(idx int, p CommandPreset) {
	m.resetForm()
	m.isEditing = true
	m.editingIdx = idx
	m.inputs[PresetFormName].SetValue(p.Name)
	m.inputs[PresetFormCmd].SetValue(p.Command)
	m.inputs[PresetFormDesc].SetValue(p.Description)
	m.inputs[PresetFormName].Focus()
}

func (m PresetsModel) Update(msg tea.Msg, client *RconClient) (PresetsModel, tea.Cmd) {
	var cmd tea.Cmd
	var cmds []tea.Cmd

	// Scenario 1: Filling dynamic parameter placeholder (e.g. kick {player_name})
	if m.paramPlaceholder != "" {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "esc":
				m.paramPlaceholder = ""
				m.fillingCommand = ""
				m.paramInput.Reset()
				return m, nil
			case "enter":
				val := strings.TrimSpace(m.paramInput.Value())
				if val == "" {
					return m, nil
				}

				// Replace placeholder in template command
				fullCommand := strings.ReplaceAll(m.fillingCommand, "{"+m.paramPlaceholder+"}", val)
				
				m.paramPlaceholder = ""
				m.fillingCommand = ""
				m.paramInput.Reset()

				// Execute the populated command
				if client != nil && client.State() == StateConnected {
					return m, func() tea.Msg {
						// This message is handled by main.go/ui_console.go to trigger command run
						return runPresetCommandMsg{command: fullCommand}
					}
				}
				return m, nil
			}
		}
		m.paramInput, cmd = m.paramInput.Update(msg)
		return m, cmd
	}

	// Scenario 2: Adding/Editing Preset Form
	if m.isEditing {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "esc":
				m.resetForm()
				return m, nil

			case "tab", "shift+tab":
				s := msg.String()
				if m.focusIndex < 3 {
					m.inputs[m.focusIndex].Blur()
				}

				if s == "tab" {
					m.focusIndex++
					if m.focusIndex > PresetFormCancel {
						m.focusIndex = PresetFormName
					}
				} else {
					m.focusIndex--
					if m.focusIndex < PresetFormName {
						m.focusIndex = PresetFormCancel
					}
				}

				if m.focusIndex < 3 {
					m.inputs[m.focusIndex].Focus()
				}

			case "up":
				if m.focusIndex < 3 {
					m.inputs[m.focusIndex].Blur()
				}
				m.focusIndex--
				if m.focusIndex < PresetFormName {
					m.focusIndex = PresetFormCancel
				}
				if m.focusIndex < 3 {
					m.inputs[m.focusIndex].Focus()
				}

			case "down":
				if m.focusIndex < 3 {
					m.inputs[m.focusIndex].Blur()
				}
				m.focusIndex++
				if m.focusIndex > PresetFormCancel {
					m.focusIndex = PresetFormName
				}
				if m.focusIndex < 3 {
					m.inputs[m.focusIndex].Focus()
				}

			case "left", "right":
				if m.focusIndex == PresetFormSubmit || m.focusIndex == PresetFormCancel {
					if m.focusIndex == PresetFormSubmit {
						m.focusIndex = PresetFormCancel
					} else {
						m.focusIndex = PresetFormSubmit
					}
				}

			case "enter":
				if m.focusIndex == PresetFormCancel {
					m.resetForm()
					return m, nil
				}

				if m.focusIndex == PresetFormSubmit || m.focusIndex == PresetFormCmd {
					name := strings.TrimSpace(m.inputs[PresetFormName].Value())
					command := strings.TrimSpace(m.inputs[PresetFormCmd].Value())
					desc := strings.TrimSpace(m.inputs[PresetFormDesc].Value())

					if name == "" || command == "" {
						m.err = "Name and Command fields are required"
						return m, nil
					}

					newPreset := CommandPreset{
						Name:        name,
						Command:     command,
						Description: desc,
					}

					if m.editingIdx == -1 {
						// Add new
						m.presets = append(m.presets, newPreset)
					} else {
						// Update existing
						m.presets[m.editingIdx] = newPreset
					}

					m.resetForm()
					return m, func() tea.Msg { return savePresetsMsg{presets: m.presets} }
				}
			}
		}

		if m.focusIndex < 3 {
			m.inputs[m.focusIndex], cmd = m.inputs[m.focusIndex].Update(msg)
			cmds = append(cmds, cmd)
		}
	} else {
		// Scenario 3: Preset List View
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "up", "k":
				if m.selectedIndex > 0 {
					m.selectedIndex--
				}
			case "down", "j":
				if m.selectedIndex < len(m.presets)-1 {
					m.selectedIndex++
				}
			case "a": // Add new
				m.resetForm()
				m.isEditing = true
				m.inputs[PresetFormName].Focus()
			case "e": // Edit
				if len(m.presets) > 0 {
					m.setupEdit(m.selectedIndex, m.presets[m.selectedIndex])
				}
			case "d": // Delete
				if len(m.presets) > 0 {
					m.presets = append(m.presets[:m.selectedIndex], m.presets[m.selectedIndex+1:]...)
					if m.selectedIndex >= len(m.presets) && len(m.presets) > 0 {
						m.selectedIndex = len(m.presets) - 1
					}
					return m, func() tea.Msg { return savePresetsMsg{presets: m.presets} }
				}
			case "enter": // Run Command
				if len(m.presets) > 0 && client != nil && client.State() == StateConnected {
					preset := m.presets[m.selectedIndex]
					
					// Detect placeholders like {player_name} or {message} using RegEx
					re := regexp.MustCompile(`\{([^}]+)\}`)
					match := re.FindStringSubmatch(preset.Command)
					
					if len(match) > 1 {
						// Found placeholder
						m.paramPlaceholder = match[1]
						m.fillingCommand = preset.Command
						m.paramInput.Placeholder = fmt.Sprintf("Enter value for %s...", match[1])
						m.paramInput.Reset()
						m.paramInput.Focus()
						return m, nil
					}

					// Standard command, no parameter needed
					return m, func() tea.Msg {
						return runPresetCommandMsg{command: preset.Command}
					}
				}
			}
		}
	}

	return m, tea.Batch(cmds...)
}

func (m PresetsModel) View(width int) string {
	// Rendering Placeholder input
	if m.paramPlaceholder != "" {
		var s strings.Builder
		s.WriteString(TitleStyle.Render("Fill Template Parameter"))
		s.WriteString("\n")
		s.WriteString(SubtitleStyle.Render(fmt.Sprintf("Command: %s", m.fillingCommand)))
		s.WriteString("\n\n")
		s.WriteString(m.paramInput.View() + "\n\n")
		s.WriteString(MutedText.Render("[Enter] Execute  [Esc] Cancel"))
		return DialogBoxStyle.Render(s.String())
	}

	// Rendering Form
	if m.isEditing {
		return m.renderForm(width)
	}

	// Rendering Normal Presets List
	var s strings.Builder
	s.WriteString(TitleStyle.Render("RCON Command Presets / Macros"))
	s.WriteString("\n")
	s.WriteString(SubtitleStyle.Render("Select a command preset. If it has {parameters}, you will be prompted. Press [Enter] to run."))
	s.WriteString("\n\n")

	if len(m.presets) == 0 {
		s.WriteString(MutedText.Render(" No presets configured. Press [a] to add a new command preset."))
		s.WriteString("\n")
		return s.String()
	}

	// Render table of presets
	header := fmt.Sprintf("  %-25s │ %-30s │ %s", "Macro Name", "Command Template", "Description")
	s.WriteString(TableHeaderStyle.Render(header) + "\n")

	for i, p := range m.presets {
		row := fmt.Sprintf("  %-25s │ %-30s │ %s", p.Name, p.Command, p.Description)
		var line string
		if i == m.selectedIndex {
			line = SelectedLineStyle.Render("➔" + row[1:])
		} else {
			line = TextStyle.Render(row)
		}
		s.WriteString(line + "\n")
	}

	s.WriteString("\n")
	s.WriteString(MutedText.Render("Commands: [↑/↓] Select Preset  [Enter] Execute  [a] Add  [e] Edit  [d] Delete"))

	return s.String()
}

func (m PresetsModel) renderForm(width int) string {
	var s strings.Builder

	title := "Add Command Preset"
	if m.editingIdx != -1 {
		title = "Edit Command Preset"
	}
	s.WriteString(TitleStyle.Render(title))
	s.WriteString("\n")

	if m.err != "" {
		s.WriteString(DangerText.Render("Error: "+m.err) + "\n\n")
	} else {
		s.WriteString("\n")
	}

	fields := []string{"Macro Name:", "Command Template (e.g. say {message}):", "Description:"}
	for i := range m.inputs {
		fieldName := fields[i]
		s.WriteString(fmt.Sprintf("  %s\n  %s\n\n", 
			MutedText.Render(fieldName), 
			m.inputs[i].View()))
	}

	// Buttons
	saveBtn := " [ Save ] "
	cancelBtn := " [ Cancel ] "

	if m.focusIndex == PresetFormSubmit {
		saveBtn = ActiveButtonStyle.Render("[ Save ]")
		cancelBtn = ButtonStyle.Render("[ Cancel ]")
	} else if m.focusIndex == PresetFormCancel {
		saveBtn = ButtonStyle.Render("[ Save ]")
		cancelBtn = ActiveButtonStyle.Render("[ Cancel ]")
	} else {
		saveBtn = ButtonStyle.Render("[ Save ]")
		cancelBtn = ButtonStyle.Render("[ Cancel ]")
	}

	s.WriteString("  " + saveBtn + " " + cancelBtn + "\n\n")
	s.WriteString(MutedText.Render("  [Tab/Shift+Tab] Navigate Fields  [Esc] Cancel"))

	return DialogBoxStyle.Render(s.String())
}

// Bubble Tea communication messages
type savePresetsMsg struct {
	presets []CommandPreset
}

type runPresetCommandMsg struct {
	command string
}
