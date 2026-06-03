package main

import (
	"github.com/charmbracelet/lipgloss"
)

// Theme Colors
var (
	ColorPrimary   = lipgloss.Color("#7D56F4") // Vibrant Violet
	ColorSecondary = lipgloss.Color("#F25D94") // Sleek Pink
	ColorSuccess   = lipgloss.Color("#00F5D4") // Bright Cyan
	ColorWarning   = lipgloss.Color("#FFBE0B") // Warm Yellow
	ColorDanger    = lipgloss.Color("#FF0055") // Electric Red
	ColorBgDark    = lipgloss.Color("#1E1E2E") // Charcoal/Mocha
	ColorBgLight   = lipgloss.Color("#313244") // Lighter Gray
	ColorText      = lipgloss.Color("#CDD6F4") // Off-white
	ColorMuted     = lipgloss.Color("#7F849C") // Cool Gray
)

// UI Component Styles
var (
	// Root container
	AppContainer = lipgloss.NewStyle().
			Padding(1, 2).
			Foreground(ColorText)

	// Main title header
	HeaderStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(ColorPrimary).
			Padding(0, 1).
			MarginBottom(1)

	// Active and inactive tabs
	ActiveTabStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorPrimary).
			Border(lipgloss.Border{
			Top:         "─",
			Bottom:      " ",
			Left:        "│",
			Right:       "│",
			TopLeft:     "╭",
			TopRight:    "╮",
			BottomLeft:  "┘",
			BottomRight: "└",
		}, true).
		Padding(0, 2)

	InactiveTabStyle = lipgloss.NewStyle().
			Foreground(ColorMuted).
			Border(lipgloss.Border{
			Top:         "─",
			Bottom:      "─",
			Left:        "│",
			Right:       "│",
			TopLeft:     "╭",
			TopRight:    "╮",
			BottomLeft:  "┴",
			BottomRight: "┴",
		}, true).
		Padding(0, 2)

	TabGapStyle = lipgloss.NewStyle().
			Border(lipgloss.Border{
			Bottom: "─",
		}, true, false, false, false).
		Foreground(ColorMuted)

	// Border containers
	MainBorderStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorPrimary).
			Padding(1)

	SidebarStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorMuted).
			Padding(1)

	// Help and status bar
	StatusLabelStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#FFFFFF")).
				Background(ColorSecondary).
				Bold(true).
				Padding(0, 1)

	StatusValStyle = lipgloss.NewStyle().
				Foreground(ColorText).
				Background(ColorBgLight).
				Padding(0, 1)

	FooterStyle = lipgloss.NewStyle().
			Foreground(ColorMuted).
			Italic(true).
			MarginTop(1)

	// Action components
	ButtonStyle = lipgloss.NewStyle().
			Foreground(ColorText).
			Background(ColorBgLight).
			Padding(0, 2).
			MarginRight(1).
			Bold(true)

	ActiveButtonStyle = ButtonStyle.
				Background(ColorPrimary).
				Foreground(lipgloss.Color("#FFFFFF"))

	DangerButtonStyle = ButtonStyle.
				Background(ColorDanger).
				Foreground(lipgloss.Color("#FFFFFF"))

	ActiveDangerButtonStyle = DangerButtonStyle.
				Background(lipgloss.Color("#FF3377"))

	// Typography & Alerts
	TitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorPrimary).
			MarginBottom(1)

	SubtitleStyle = lipgloss.NewStyle().
			Foreground(ColorMuted).
			MarginBottom(1)

	SuccessText = lipgloss.NewStyle().Foreground(ColorSuccess)
	WarningText = lipgloss.NewStyle().Foreground(ColorWarning)
	DangerText  = lipgloss.NewStyle().Foreground(ColorDanger)
	MutedText   = lipgloss.NewStyle().Foreground(ColorMuted)
	PrimaryText = lipgloss.NewStyle().Foreground(ColorPrimary)
	TextStyle   = lipgloss.NewStyle().Foreground(ColorText)

	// Interactive Lists / Tables
	SelectedLineStyle = lipgloss.NewStyle().
				Background(ColorBgLight).
				Foreground(ColorPrimary).
				Bold(true)

	TableHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(ColorPrimary).
				Border(lipgloss.NormalBorder(), false, false, true, false).
				BorderForeground(ColorMuted)

	TableCellStyle = lipgloss.NewStyle().
			Padding(0, 1)

	// Popups / Modals
	DialogBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorPrimary).
			Padding(1, 2).
			Background(ColorBgDark)
)
