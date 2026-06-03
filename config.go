package main

import (
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"
	"gopkg.in/yaml.v3"
)

type ServerProfile struct {
	ID       string `yaml:"id"`
	Name     string `yaml:"name"`
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	Password string `yaml:"password"`
	GameType string `yaml:"game_type"` // "source", "minecraft", "custom"
}

type CommandPreset struct {
	Name        string `yaml:"name"`
	Command     string `yaml:"command"`
	Description string `yaml:"description"`
}

type Config struct {
	LlmProvider             string          `yaml:"llm_provider"` // "openai", "anthropic", "gemini", "compatible", "ollama", "local"
	ApiKey                  string          `yaml:"api_key"`
	BaseUrl                 string          `yaml:"base_url"`
	Model                   string          `yaml:"model"`
	SetupDone               bool            `yaml:"setup_done"`
	EnableMinecraftRegistry bool            `yaml:"enable_minecraft_registry"`
	Servers                 []ServerProfile `yaml:"servers"`
	Presets                 []CommandPreset `yaml:"presets"`
	CommandFrequencies      map[string]int  `yaml:"command_frequencies"`
	NotificationKeywords    []string        `yaml:"notification_keywords"`
}

const configFilename = "config.yaml"

func getConfigPath() (string, error) {
	// Try local directory first
	if _, err := os.Stat(configFilename); err == nil {
		return configFilename, nil
	}

	// Otherwise, use user config dir
	configDir, err := os.UserConfigDir()
	if err != nil {
		return configFilename, nil
	}

	appConfigDir := filepath.Join(configDir, "jarcon")
	if err := os.MkdirAll(appConfigDir, 0755); err != nil {
		return configFilename, nil
	}

	return filepath.Join(appConfigDir, configFilename), nil
}

func LoadConfig() (*Config, error) {
	path, err := getConfigPath()
	if err != nil {
		return nil, err
	}

	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Return config with setup_done = false so wizard triggers
			defaultConfig := getDefaultConfig()
			defaultConfig.SetupDone = false
			return defaultConfig, nil
		}
		return nil, err
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	// Resolve passwords in memory
	for i := range cfg.Servers {
		cfg.Servers[i].Password = ResolvePassword(cfg.Servers[i].ID, cfg.Servers[i].Password)
	}

	if len(cfg.Presets) == 0 {
		cfg.Presets = getDefaultPresets()
	}

	if cfg.CommandFrequencies == nil {
		cfg.CommandFrequencies = make(map[string]int)
	}

	if cfg.NotificationKeywords == nil {
		cfg.NotificationKeywords = []string{"banned", "kicked", "warning", "error", "failed"}
	}

	return &cfg, nil
}

func SaveConfig(cfg *Config) error {
	path, err := getConfigPath()
	if err != nil {
		return err
	}

	// Clone the config struct to secure passwords without modifying running memory passwords
	var clone Config
	clone.LlmProvider = cfg.LlmProvider
	clone.ApiKey = cfg.ApiKey
	clone.BaseUrl = cfg.BaseUrl
	clone.Model = cfg.Model
	clone.SetupDone = cfg.SetupDone
	clone.EnableMinecraftRegistry = cfg.EnableMinecraftRegistry
	clone.Presets = cfg.Presets
	clone.CommandFrequencies = cfg.CommandFrequencies
	clone.NotificationKeywords = cfg.NotificationKeywords
	clone.Servers = make([]ServerProfile, len(cfg.Servers))
	for i, s := range cfg.Servers {
		clone.Servers[i] = s
		clone.Servers[i].Password = SecurePassword(s.ID, s.Password)
	}

	data, err := yaml.Marshal(&clone)
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0600)
}

func getDefaultConfig() *Config {
	return &Config{
		LlmProvider:             "local",
		SetupDone:               false,
		EnableMinecraftRegistry: true, // Enabled by default
		Servers: []ServerProfile{
			{
				ID:       "1",
				Name:     "Local Minecraft Server",
				Host:     "127.0.0.1",
				Port:     "25575",
				Password: "minecraft_rcon",
				GameType: "minecraft",
			},
			{
				ID:       "2",
				Name:     "CS2 Community Server",
				Host:     "127.0.0.1",
				Port:     "27015",
				Password: "cs2_rcon_password",
				GameType: "source",
			},
		},
		Presets:                 getDefaultPresets(),
		CommandFrequencies:      make(map[string]int),
		NotificationKeywords:    []string{"banned", "kicked", "warning", "error", "failed"},
	}
}

func getDefaultPresets() []CommandPreset {
	return []CommandPreset{
		{
			Name:        "Broadcast Message",
			Command:     "say Hello everyone! Welcome to the server.",
			Description: "Send a global chat message to all players.",
		},
		{
			Name:        "Server Status",
			Command:     "status",
			Description: "Display server details, uptime, network stats, and player list.",
		},
		{
			Name:        "List Players",
			Command:     "list",
			Description: "List online players (Minecraft-specific).",
		},
		{
			Name:        "Change Map / Level",
			Command:     "changelevel de_dust2",
			Description: "Change the current game map (Source engine).",
		},
		{
			Name:        "Kick Player (Template)",
			Command:     "kick {player_name}",
			Description: "Kick a player by username or ID.",
		},
		{
			Name:        "Ban Player (Template)",
			Command:     "ban {player_name} 60",
			Description: "Ban a player for a specified duration in minutes.",
		},
		{
			Name:        "Save World",
			Command:     "save-all",
			Description: "Force save server state to disk (Minecraft).",
		},
	}
}

const keyringService = "jarcon"

func ResolvePassword(id string, diskPassword string) string {
	if strings.HasPrefix(diskPassword, "keyring:") {
		pw, err := keyring.Get(keyringService, id)
		if err == nil {
			return pw
		}
	}
	if strings.HasPrefix(diskPassword, "obfuscated:") {
		return deobfuscate(strings.TrimPrefix(diskPassword, "obfuscated:"))
	}
	return diskPassword
}

func SecurePassword(id string, password string) string {
	if password == "" {
		return ""
	}
	err := keyring.Set(keyringService, id, password)
	if err == nil {
		return "keyring:" + id
	}
	// Fallback to basic obfuscation on disk
	return "obfuscated:" + obfuscate(password)
}

func obfuscate(s string) string {
	b := []byte(s)
	for i := range b {
		b[i] = b[i] ^ 0x5A
	}
	return base64.StdEncoding.EncodeToString(b)
}

func deobfuscate(s string) string {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return s
	}
	for i := range b {
		b[i] = b[i] ^ 0x5A
	}
	return string(b)
}

type Keybindings struct {
	Quit              string `yaml:"quit"`
	TabNext           string `yaml:"tab_next"`
	ConsoleClear      string `yaml:"console_clear"`
	ConsoleExport     string `yaml:"console_export"`
	ConsoleSearch     string `yaml:"console_search"`
	ConsoleAutoscroll string `yaml:"console_autoscroll"`
	PlayerRefresh     string `yaml:"player_refresh"`
	PlayerKick        string `yaml:"player_kick"`
	PlayerBan         string `yaml:"player_ban"`
	PlayerPm          string `yaml:"player_pm"`
	PlayerOp          string `yaml:"player_op"`
	PlayerDeop        string `yaml:"player_deop"`
	McSaveAll         string `yaml:"mc_save_all"`
	McWhitelist       string `yaml:"mc_whitelist"`
	McReload          string `yaml:"mc_reload"`
	McStop            string `yaml:"mc_stop"`
}

const keybindingsFilename = "keybindings.yaml"

var Keys = LoadKeybindings()

func getKeybindingsPath() (string, error) {
	if _, err := os.Stat(keybindingsFilename); err == nil {
		return keybindingsFilename, nil
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return keybindingsFilename, nil
	}
	appConfigDir := filepath.Join(configDir, "jarcon")
	_ = os.MkdirAll(appConfigDir, 0755)
	return filepath.Join(appConfigDir, keybindingsFilename), nil
}

func LoadKeybindings() *Keybindings {
	kb := &Keybindings{
		Quit:              "ctrl+c",
		TabNext:           "tab",
		ConsoleClear:      "ctrl+l",
		ConsoleExport:     "ctrl+s",
		ConsoleSearch:     "ctrl+f",
		ConsoleAutoscroll: "ctrl+t",
		PlayerRefresh:     "r",
		PlayerKick:        "k",
		PlayerBan:         "b",
		PlayerPm:          "p",
		PlayerOp:          "o",
		PlayerDeop:        "O",
		McSaveAll:         "s",
		McWhitelist:       "w",
		McReload:          "l",
		McStop:            "x",
	}

	path, err := getKeybindingsPath()
	if err != nil {
		return kb
	}

	file, err := os.Open(path)
	if err != nil {
		_ = SaveKeybindings(kb)
		return kb
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return kb
	}

	var loaded Keybindings
	if err := yaml.Unmarshal(data, &loaded); err == nil {
		if loaded.Quit != "" { kb.Quit = loaded.Quit }
		if loaded.TabNext != "" { kb.TabNext = loaded.TabNext }
		if loaded.ConsoleClear != "" { kb.ConsoleClear = loaded.ConsoleClear }
		if loaded.ConsoleExport != "" { kb.ConsoleExport = loaded.ConsoleExport }
		if loaded.ConsoleSearch != "" { kb.ConsoleSearch = loaded.ConsoleSearch }
		if loaded.ConsoleAutoscroll != "" { kb.ConsoleAutoscroll = loaded.ConsoleAutoscroll }
		if loaded.PlayerRefresh != "" { kb.PlayerRefresh = loaded.PlayerRefresh }
		if loaded.PlayerKick != "" { kb.PlayerKick = loaded.PlayerKick }
		if loaded.PlayerBan != "" { kb.PlayerBan = loaded.PlayerBan }
		if loaded.PlayerPm != "" { kb.PlayerPm = loaded.PlayerPm }
		if loaded.PlayerOp != "" { kb.PlayerOp = loaded.PlayerOp }
		if loaded.PlayerDeop != "" { kb.PlayerDeop = loaded.PlayerDeop }
		if loaded.McSaveAll != "" { kb.McSaveAll = loaded.McSaveAll }
		if loaded.McWhitelist != "" { kb.McWhitelist = loaded.McWhitelist }
		if loaded.McReload != "" { kb.McReload = loaded.McReload }
		if loaded.McStop != "" { kb.McStop = loaded.McStop }
	}

	return kb
}

func SaveKeybindings(kb *Keybindings) error {
	path, err := getKeybindingsPath()
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(kb)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}
