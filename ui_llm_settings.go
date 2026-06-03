package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type LlmSettingsFormIndex int

const (
	FormLlmProvider LlmSettingsFormIndex = iota
	FormLlmApiKey
	FormLlmBaseUrl
	FormLlmModel
	FormLlmRegistry
	FormLlmSave
	FormLlmReset
)

type LlmSettingsModel struct {
	inputs     []textinput.Model
	focusIndex LlmSettingsFormIndex
	
	// Form values
	providers   []string
	providerIdx int
	registryOn  bool
	
	statusMsg string
	err       string
}

func NewLlmSettingsModel() LlmSettingsModel {
	inputs := make([]textinput.Model, 3)
	for i := range inputs {
		inputs[i] = textinput.New()
		inputs[i].CharLimit = 128
	}

	inputs[0].Placeholder = "Enter your API Key..."
	inputs[0].EchoMode = textinput.EchoPassword
	inputs[0].EchoCharacter = '•'
	
	inputs[1].Placeholder = "Base URL (e.g. http://localhost:4096/v1)"
	inputs[2].Placeholder = "Model Name (e.g. opencode-agent)"

	providers := []string{
		"openai",
		"anthropic",
		"gemini",
		"compatible",
		"ollama",
		"opencode",
		"pi",
		"local",
	}

	return LlmSettingsModel{
		inputs:      inputs,
		focusIndex:  FormLlmProvider,
		providers:   providers,
		providerIdx: 7, // Default local simulator
		registryOn:  true,
	}
}

func (m LlmSettingsModel) InitFromConfig(cfg *Config) LlmSettingsModel {
	if cfg == nil {
		return m
	}
	
	m.statusMsg = ""
	m.err = ""
	
	// Set provider index
	for i, p := range m.providers {
		if p == cfg.LlmProvider {
			m.providerIdx = i
			break
		}
	}
	
	m.inputs[0].SetValue(cfg.ApiKey)
	m.inputs[1].SetValue(cfg.BaseUrl)
	m.inputs[2].SetValue(cfg.Model)
	m.registryOn = cfg.EnableMinecraftRegistry
	
	// Reset inputs focus
	for i := range m.inputs {
		m.inputs[i].Blur()
	}
	m.focusIndex = FormLlmProvider
	
	return m
}

func (m LlmSettingsModel) Update(msg tea.Msg, cfg *Config) (LlmSettingsModel, tea.Cmd) {
	var cmd tea.Cmd
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		m.statusMsg = ""
		m.err = ""
		
		switch msg.String() {
		case "esc":
			// Switch focus back to provider
			for i := range m.inputs {
				m.inputs[i].Blur()
			}
			m.focusIndex = FormLlmProvider
			return m, nil

		case "tab", "shift+tab":
			s := msg.String()
			
			// Blur previous inputs
			if m.focusIndex >= FormLlmApiKey && m.focusIndex <= FormLlmModel {
				m.inputs[m.focusIndex-1].Blur()
			}

			if s == "tab" {
				m.focusIndex++
				if m.focusIndex > FormLlmReset {
					m.focusIndex = FormLlmProvider
				}
			} else {
				m.focusIndex--
				if m.focusIndex < FormLlmProvider {
					m.focusIndex = FormLlmReset
				}
			}

			// Focus new input if applicable
			if m.focusIndex >= FormLlmApiKey && m.focusIndex <= FormLlmModel {
				m.inputs[m.focusIndex-1].Focus()
			}

		case "up":
			// Blur previous input
			if m.focusIndex >= FormLlmApiKey && m.focusIndex <= FormLlmModel {
				m.inputs[m.focusIndex-1].Blur()
			}
			m.focusIndex--
			if m.focusIndex < FormLlmProvider {
				m.focusIndex = FormLlmReset
			}
			if m.focusIndex >= FormLlmApiKey && m.focusIndex <= FormLlmModel {
				m.inputs[m.focusIndex-1].Focus()
			}

		case "down":
			// Blur previous input
			if m.focusIndex >= FormLlmApiKey && m.focusIndex <= FormLlmModel {
				m.inputs[m.focusIndex-1].Blur()
			}
			m.focusIndex++
			if m.focusIndex > FormLlmReset {
				m.focusIndex = FormLlmProvider
			}
			if m.focusIndex >= FormLlmApiKey && m.focusIndex <= FormLlmModel {
				m.inputs[m.focusIndex-1].Focus()
			}

		case "left":
			if m.focusIndex == FormLlmProvider {
				m.providerIdx--
				if m.providerIdx < 0 {
					m.providerIdx = len(m.providers) - 1
				}
				// Auto-fill placeholders for providers
				m.updatePlaceholders()
			} else if m.focusIndex == FormLlmSave || m.focusIndex == FormLlmReset {
				if m.focusIndex == FormLlmSave {
					m.focusIndex = FormLlmReset
				} else {
					m.focusIndex = FormLlmSave
				}
			}

		case "right":
			if m.focusIndex == FormLlmProvider {
				m.providerIdx++
				if m.providerIdx >= len(m.providers) {
					m.providerIdx = 0
				}
				m.updatePlaceholders()
			} else if m.focusIndex == FormLlmSave || m.focusIndex == FormLlmReset {
				if m.focusIndex == FormLlmSave {
					m.focusIndex = FormLlmReset
				} else {
					m.focusIndex = FormLlmSave
				}
			}

		case " ", "enter":
			if m.focusIndex == FormLlmRegistry {
				m.registryOn = !m.registryOn
				return m, nil
			}
			
			if m.focusIndex == FormLlmSave || (msg.String() == "enter" && m.focusIndex > FormLlmModel) {
				prov := m.providers[m.providerIdx]
				key := strings.TrimSpace(m.inputs[0].Value())
				url := strings.TrimSpace(m.inputs[1].Value())
				model := strings.TrimSpace(m.inputs[2].Value())

				// Basic validation for API-required providers
				if (prov == "openai" || prov == "anthropic" || prov == "gemini" || prov == "compatible") && key == "" {
					m.err = "API Key cannot be empty for " + strings.Title(prov) + "!"
					return m, nil
				}

				return m, func() tea.Msg {
					return saveLlmSettingsMsg{
						provider: prov,
						apiKey:   key,
						baseUrl:  url,
						model:    model,
						registry: m.registryOn,
					}
				}
			}

			if m.focusIndex == FormLlmReset {
				m.providerIdx = 7 // local
				m.inputs[0].Reset()
				m.inputs[1].Reset()
				m.inputs[2].Reset()
				m.registryOn = true
				m.updatePlaceholders()
				m.statusMsg = "Form values reset to simulator defaults."
				return m, nil
			}
		}
	}

	// Update text inputs
	if m.focusIndex >= FormLlmApiKey && m.focusIndex <= FormLlmModel {
		idx := m.focusIndex - 1
		m.inputs[idx], cmd = m.inputs[idx].Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m *LlmSettingsModel) updatePlaceholders() {
	prov := m.providers[m.providerIdx]
	switch prov {
	case "openai":
		m.inputs[1].Placeholder = "https://api.openai.com/v1"
		m.inputs[2].Placeholder = "gpt-4o-mini"
		m.inputs[1].SetValue("https://api.openai.com/v1")
		m.inputs[2].SetValue("gpt-4o-mini")
	case "anthropic":
		m.inputs[1].Placeholder = "https://api.anthropic.com/v1"
		m.inputs[2].Placeholder = "claude-3-haiku-20240307"
		m.inputs[1].SetValue("https://api.anthropic.com/v1")
		m.inputs[2].SetValue("claude-3-haiku-20240307")
	case "gemini":
		m.inputs[1].Placeholder = "https://generativelanguage.googleapis.com"
		m.inputs[2].Placeholder = "gemini-1.5-flash"
		m.inputs[1].SetValue("https://generativelanguage.googleapis.com")
		m.inputs[2].SetValue("gemini-1.5-flash")
	case "compatible":
		m.inputs[1].Placeholder = "https://api.groq.com/openai/v1"
		m.inputs[2].Placeholder = "llama3-8b-8192"
		m.inputs[1].SetValue("https://api.groq.com/openai/v1")
		m.inputs[2].SetValue("llama3-8b-8192")
	case "ollama":
		m.inputs[1].Placeholder = "http://localhost:11434"
		m.inputs[2].Placeholder = "llama3"
		m.inputs[1].SetValue("http://localhost:11434")
		m.inputs[2].SetValue("llama3")
	case "opencode":
		m.inputs[1].Placeholder = "http://localhost:4096/v1"
		m.inputs[2].Placeholder = "opencode-agent"
		m.inputs[1].SetValue("http://localhost:4096/v1")
		m.inputs[2].SetValue("opencode-agent")
	case "pi":
		m.inputs[1].Placeholder = "http://localhost:8080/v1"
		m.inputs[2].Placeholder = "pi-agent"
		m.inputs[1].SetValue("http://localhost:8080/v1")
		m.inputs[2].SetValue("pi-agent")
	default:
		m.inputs[1].Placeholder = "N/A (Local Simulator)"
		m.inputs[2].Placeholder = "N/A"
		m.inputs[1].SetValue("")
		m.inputs[2].SetValue("")
	}
}

func (m LlmSettingsModel) View(width int) string {
	var s strings.Builder

	s.WriteString(TitleStyle.Render("🤖 CO-PILOT AI SETTINGS"))
	s.WriteString("\n")
	s.WriteString(SubtitleStyle.Render("Configure LLM Providers, local OpenCode/Pi SDK endpoints, and RCON tool options."))
	s.WriteString("\n\n")

	if m.statusMsg != "" {
		s.WriteString(SuccessText.Render(m.statusMsg) + "\n\n")
	}
	if m.err != "" {
		s.WriteString(DangerText.Render("Error: "+m.err) + "\n\n")
	}

	// 1. Provider select row
	provLabel := "  LLM Provider:       "
	provVal := fmt.Sprintf("◀  %s  ▶", strings.ToUpper(m.providers[m.providerIdx]))
	if m.focusIndex == FormLlmProvider {
		s.WriteString(SelectedLineStyle.Render(provLabel + provVal) + "\n\n")
	} else {
		s.WriteString(TextStyle.Render(provLabel) + PrimaryText.Render(provVal) + "\n\n")
	}

	// 2. API Key row
	apiKeyLabel := "  API Token/Key:      "
	if m.focusIndex == FormLlmApiKey {
		s.WriteString(SelectedLineStyle.Render(apiKeyLabel) + "\n  " + m.inputs[0].View() + "\n\n")
	} else {
		s.WriteString(TextStyle.Render(apiKeyLabel) + "\n  " + m.inputs[0].View() + "\n\n")
	}

	// 3. Base URL row
	urlLabel := "  Base URL Address:   "
	if m.focusIndex == FormLlmBaseUrl {
		s.WriteString(SelectedLineStyle.Render(urlLabel) + "\n  " + m.inputs[1].View() + "\n\n")
	} else {
		s.WriteString(TextStyle.Render(urlLabel) + "\n  " + m.inputs[1].View() + "\n\n")
	}

	// 4. Model Name row
	modelLabel := "  Model Name:         "
	if m.focusIndex == FormLlmModel {
		s.WriteString(SelectedLineStyle.Render(modelLabel) + "\n  " + m.inputs[2].View() + "\n\n")
	} else {
		s.WriteString(TextStyle.Render(modelLabel) + "\n  " + m.inputs[2].View() + "\n\n")
	}

	// 5. Registry Checkbox row
	check := "[ ]"
	if m.registryOn {
		check = "[x]"
	}
	regLine := fmt.Sprintf("  %s Enable Minecraft extended item autocomplete", check)
	if m.focusIndex == FormLlmRegistry {
		s.WriteString(SelectedLineStyle.Render(regLine) + "\n\n")
	} else {
		s.WriteString(TextStyle.Render(regLine) + "\n\n")
	}

	// 6. Action buttons
	s.WriteString("  ")
	saveBtn := " [ Save Settings ] "
	resetBtn := " [ Reset Form ] "

	if m.focusIndex == FormLlmSave {
		s.WriteString(ActiveButtonStyle.Render(saveBtn))
	} else {
		s.WriteString(ButtonStyle.Render(saveBtn))
	}

	s.WriteString("   ")

	if m.focusIndex == FormLlmReset {
		s.WriteString(ActiveDangerButtonStyle.Render(resetBtn))
	} else {
		s.WriteString(DangerButtonStyle.Render(resetBtn))
	}
	s.WriteString("\n\n")

	s.WriteString(MutedText.Render("Navigate: [Tab] / [Shift+Tab] / [↑/↓]  Cycle Provider: [←/→]  Toggle Registry: [Space]  Confirm: [Enter]"))

	return MainBorderStyle.Render(s.String())
}

type saveLlmSettingsMsg struct {
	provider string
	apiKey   string
	baseUrl  string
	model    string
	registry bool
}
