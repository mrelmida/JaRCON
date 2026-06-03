package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type WizardStep int

const (
	StepSelectProvider WizardStep = iota
	StepInputKey
	StepInputUrlModel
)

type WizardModel struct {
	step        WizardStep
	providerIdx int
	inputs      []textinput.Model
	focusIdx    int // input focus in step 3
	err         string
}

var wizardProviders = []struct {
	ID   string
	Name string
	Desc string
}{
	{"openai", "OpenAI Chat completions", "Use ChatGPT (gpt-4o-mini). Requires OPENAI_API_KEY."},
	{"anthropic", "Anthropic Claude", "Use Claude (claude-3-haiku). Requires ANTHROPIC_API_KEY."},
	{"gemini", "Google Gemini", "Use Gemini (gemini-1.5-flash). Requires GEMINI_API_KEY."},
	{"compatible", "OpenAI-Compatible Custom Endpoint", "Use Groq, Together, etc. Requires Base URL and API Key."},
	{"ollama", "Ollama (Local or Cloud)", "Use local llama3 or cloud model. Requires Base URL (e.g. http://localhost:11434)."},
	{"opencode", "OpenCode SDK", "Use local OpenCode server. Requires Base URL (default http://localhost:4096/v1)."},
	{"pi", "Pi SDK", "Use local Pi Agent server. Requires Base URL (default http://localhost:8080/v1)."},
	{"local", "Offline Simulator Only (Default)", "Local co-pilot. Offline, no API keys or internet required."},
}

func NewWizardModel() WizardModel {
	inputs := make([]textinput.Model, 3)
	for i := range inputs {
		inputs[i] = textinput.New()
		inputs[i].CharLimit = 128
	}
	
	inputs[0].Placeholder = "Paste your API Key here..."
	inputs[0].EchoMode = textinput.EchoPassword
	inputs[0].EchoCharacter = '•'

	inputs[1].Placeholder = "http://localhost:11434" // Base URL
	inputs[2].Placeholder = "llama3"                 // Model name

	return WizardModel{
		step:        StepSelectProvider,
		providerIdx: 7, // Default is local simulator (now at index 7)
		inputs:      inputs,
		focusIdx:    0,
	}
}

func (m WizardModel) Update(msg tea.Msg) (WizardModel, tea.Cmd) {
	var cmd tea.Cmd
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit

		case "esc":
			m.err = ""
			if m.step == StepInputKey {
				m.step = StepSelectProvider
			} else if m.step == StepInputUrlModel {
				prov := wizardProviders[m.providerIdx].ID
				if prov == "ollama" || prov == "opencode" || prov == "pi" {
					m.step = StepSelectProvider
				} else {
					m.step = StepInputKey
				}
			}
			return m, nil

		case "enter":
			m.err = ""
			prov := wizardProviders[m.providerIdx].ID

			switch m.step {
			case StepSelectProvider:
				if prov == "local" {
					// Finish immediately
					return m, func() tea.Msg {
						return wizardCompleteMsg{
							provider: "local",
						}
					}
				} else if prov == "ollama" || prov == "opencode" || prov == "pi" {
					if prov == "opencode" {
						m.inputs[1].Placeholder = "http://localhost:4096/v1"
						m.inputs[2].Placeholder = "opencode-agent"
						m.inputs[1].SetValue("http://localhost:4096/v1")
						m.inputs[2].SetValue("opencode-agent")
					} else if prov == "pi" {
						m.inputs[1].Placeholder = "http://localhost:8080/v1"
						m.inputs[2].Placeholder = "pi-agent"
						m.inputs[1].SetValue("http://localhost:8080/v1")
						m.inputs[2].SetValue("pi-agent")
					} else {
						m.inputs[1].Placeholder = "http://localhost:11434"
						m.inputs[2].Placeholder = "llama3"
						m.inputs[1].SetValue("http://localhost:11434")
						m.inputs[2].SetValue("llama3")
					}
					m.inputs[1].Focus()
					m.focusIdx = 0
					m.step = StepInputUrlModel
				} else {
					m.inputs[0].Reset()
					m.inputs[0].Focus()
					m.step = StepInputKey
				}

			case StepInputKey:
				key := strings.TrimSpace(m.inputs[0].Value())
				if key == "" {
					m.err = "API Key cannot be empty!"
					return m, nil
				}
				
				if prov == "compatible" {
					m.inputs[1].Placeholder = "https://api.groq.com/openai/v1"
					m.inputs[2].Placeholder = "llama3-8b-8192"
					m.inputs[1].SetValue("https://api.groq.com/openai/v1")
					m.inputs[2].SetValue("llama3-8b-8192")
					m.inputs[1].Focus()
					m.focusIdx = 0
					m.step = StepInputUrlModel
				} else {
					// Finish for OpenAI/Anthropic/Gemini
					return m, func() tea.Msg {
						return wizardCompleteMsg{
							provider: prov,
							apiKey:   key,
						}
					}
				}

			case StepInputUrlModel:
				url := strings.TrimSpace(m.inputs[1].Value())
				model := strings.TrimSpace(m.inputs[2].Value())

				if url == "" {
					url = m.inputs[1].Placeholder
				}
				if model == "" {
					model = m.inputs[2].Placeholder
				}

				key := strings.TrimSpace(m.inputs[0].Value())

				return m, func() tea.Msg {
					return wizardCompleteMsg{
						provider: prov,
						apiKey:   key,
						baseUrl:  url,
						model:    model,
					}
				}
			}

		case "up":
			if m.step == StepSelectProvider {
				if m.providerIdx > 0 {
					m.providerIdx--
				}
			} else if m.step == StepInputUrlModel {
				m.inputs[m.focusIdx+1].Blur()
				m.focusIdx--
				if m.focusIdx < 0 {
					m.focusIdx = 1
				}
				m.inputs[m.focusIdx+1].Focus()
			}

		case "down":
			if m.step == StepSelectProvider {
				if m.providerIdx < len(wizardProviders)-1 {
					m.providerIdx++
				}
			} else if m.step == StepInputUrlModel {
				m.inputs[m.focusIdx+1].Blur()
				m.focusIdx++
				if m.focusIdx > 1 {
					m.focusIdx = 0
				}
				m.inputs[m.focusIdx+1].Focus()
			}

		case "tab", "shift+tab":
			if m.step == StepInputUrlModel {
				s := msg.String()
				m.inputs[m.focusIdx+1].Blur()
				if s == "tab" {
					m.focusIdx++
					if m.focusIdx > 1 {
						m.focusIdx = 0
					}
				} else {
					m.focusIdx--
					if m.focusIdx < 0 {
						m.focusIdx = 1
					}
				}
				m.inputs[m.focusIdx+1].Focus()
			}
		}
	}

	// Update text inputs
	if m.step == StepInputKey {
		m.inputs[0], cmd = m.inputs[0].Update(msg)
		cmds = append(cmds, cmd)
	} else if m.step == StepInputUrlModel {
		m.inputs[1], cmd = m.inputs[1].Update(msg)
		cmds = append(cmds, cmd)
		m.inputs[2], cmd = m.inputs[2].Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m WizardModel) View(width int) string {
	var s strings.Builder

	s.WriteString(TitleStyle.Render("⚡ RCON CLIENT INITIAL SETUP WIZARD ⚡"))
	s.WriteString("\n")
	s.WriteString(SubtitleStyle.Render("Configure your default AI Co-Pilot settings. Settings will be saved to 'config.yaml'."))
	s.WriteString("\n\n")

	if m.err != "" {
		s.WriteString(DangerText.Render("Error: "+m.err) + "\n\n")
	}

	switch m.step {
	case StepSelectProvider:
		s.WriteString(PrimaryAccentText("Select your preferred AI Co-Pilot provider:") + "\n\n")
		for i, p := range wizardProviders {
			var line string
			info := fmt.Sprintf(" %-38s │ %s", p.Name, p.Desc)
			if i == m.providerIdx {
				line = SelectedLineStyle.Render("➔" + info)
			} else {
				line = "  " + TextStyle.Render(info)
			}
			s.WriteString(line + "\n")
		}
		s.WriteString("\n" + MutedText.Render("[↑/↓] Navigate  [Enter] Select Provider"))

	case StepInputKey:
		prov := wizardProviders[m.providerIdx].Name
		s.WriteString(fmt.Sprintf("%s\n\n", PrimaryAccentText("Enter API Credentials for "+prov)))
		s.WriteString(fmt.Sprintf("  %s\n  %s\n\n", 
			MutedText.Render("API Token Key:"), 
			m.inputs[0].View()))
		s.WriteString(MutedText.Render("[Enter] Save & Finish  [Esc] Go Back"))

	case StepInputUrlModel:
		prov := wizardProviders[m.providerIdx].Name
		s.WriteString(fmt.Sprintf("%s\n\n", PrimaryAccentText("Enter Connection Details for "+prov)))
		
		s.WriteString(fmt.Sprintf("  %s\n  %s\n\n", 
			MutedText.Render("Base URL Address:"), 
			m.inputs[1].View()))
		
		s.WriteString(fmt.Sprintf("  %s\n  %s\n\n", 
			MutedText.Render("Model Name (e.g. llama3):"), 
			m.inputs[2].View()))

		s.WriteString(MutedText.Render("[Tab/Shift+Tab] Switch Inputs  [Enter] Confirm & Finish  [Esc] Go Back"))
	}

	return DialogBoxStyle.Render(s.String())
}

type wizardCompleteMsg struct {
	provider string
	apiKey   string
	baseUrl  string
	model    string
}
