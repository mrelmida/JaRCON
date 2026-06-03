package main

import (
	"regexp"
	"strconv"
	"strings"
)

type Player struct {
	ID        string
	Name      string
	UniqueID  string
	Connected string
	Ping      int
	Loss      int
	State     string
	Address   string
}

var (
	// Matches lines like:
	// #      userid name                uniqueid            connected ping loss state  adr
	// #       2 1 "PlayerOne"         STEAM_1:0:12345678  12:34       42    0 active 127.0.0.1:27005
	// #      13 12 "Some Name"         STEAM_1:1:22334455  10:05       23    0 active 10.0.0.5:27005
	// Or CS2 format:
	// # 2 "PlayerOne" STEAM_1:0:12345678 12:34 42 0 active 127.0.0.1:27005
	// Or Rust format:
	// id name ping ip ping connected
	// Let's make a regex that parses common Source format:
	sourcePlayerRegex = regexp.MustCompile(`^\s*#\s+(\d+)\s+(?:\d+\s+)?(?:["']([^"']+)["']|([^\s"]+))\s+([A-Z0-9_:]+)\s+([\d:]+)\s+(\d+)\s+(\d+)\s+(\w+)(?:\s+([\d.:]+))?`)
	
	// Rust specific status output format parser:
	// Rust status usually prints a table:
	// id name steamid ping ip port
	// 76561198000000000 "Name" 45 "127.0.0.1" 28017
	rustPlayerRegex = regexp.MustCompile(`^\s*(\d{17})\s+["']([^"']+)["']\s+(\d+)\s+["']([\d.]+)["']\s+\d+`)
)

func ParsePlayers(rawOutput string, gameType string) []Player {
	var players []Player

	if gameType == "minecraft" {
		return parseMinecraftPlayers(rawOutput)
	}

	lines := strings.Split(rawOutput, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		
		// Attempt Source engine status parsing
		if strings.HasPrefix(line, "#") {
			matches := sourcePlayerRegex.FindStringSubmatch(line)
			if len(matches) >= 9 {
				name := matches[2]
				if name == "" {
					name = matches[3]
				}
				ping, _ := strconv.Atoi(matches[6])
				loss, _ := strconv.Atoi(matches[7])
				
				addr := ""
				if len(matches) > 9 {
					addr = matches[9]
				}

				players = append(players, Player{
					ID:        matches[1],
					Name:      name,
					UniqueID:  matches[4],
					Connected: matches[5],
					Ping:      ping,
					Loss:      loss,
					State:     matches[8],
					Address:   addr,
				})
				continue
			}
		}

		// Attempt Rust status parsing
		// Example: 76561198012345678 "GamerGuy" 50 "1.2.3.4" 5231
		matchesRust := rustPlayerRegex.FindStringSubmatch(line)
		if len(matchesRust) >= 5 {
			ping, _ := strconv.Atoi(matchesRust[3])
			players = append(players, Player{
				ID:        matchesRust[1],
				Name:      matchesRust[2],
				UniqueID:  matchesRust[1],
				Connected: "N/A",
				Ping:      ping,
				Loss:      0,
				State:     "active",
				Address:   matchesRust[4],
			})
		}
	}

	// If no players parsed but the text contains standard player-like names (or if player line parsing failed),
	// we check if we can fall back to parsing minecraft-like list in case they specified Source but it's Minecraft.
	if len(players) == 0 && (strings.Contains(rawOutput, "players online:") || strings.Contains(rawOutput, "There are")) {
		return parseMinecraftPlayers(rawOutput)
	}

	return players
}

func parseMinecraftPlayers(rawOutput string) []Player {
	var players []Player
	lines := strings.Split(rawOutput, "\n")
	for _, line := range lines {
		lineLower := strings.ToLower(line)
		// Check for common `/list` output patterns case-insensitively
		if strings.Contains(lineLower, "players online") || 
		   strings.Contains(lineLower, "player online") || 
		   strings.Contains(lineLower, "players (") || 
		   strings.Contains(lineLower, "online players") ||
		   strings.Contains(lineLower, "there are") {
			
			colonIdx := strings.LastIndex(line, ":")
			if colonIdx != -1 {
				playerPart := line[colonIdx+1:]
				playerPart = strings.TrimSpace(playerPart)
				if playerPart == "" {
					continue
				}
				// Split by comma
				names := strings.Split(playerPart, ",")
				for i, name := range names {
					name = strings.TrimSpace(name)
					// Remove prefixes like OP indicator (e.g. "*Player" or "[Admins] Player")
					name = strings.TrimPrefix(name, "*")
					if name == "" {
						continue
					}
					// Extract player name, skipping prefix tags like [Admin] or <VIP>
					parts := strings.Fields(name)
					var finalName string
					for _, part := range parts {
						if !strings.HasPrefix(part, "[") && !strings.HasSuffix(part, "]") &&
						   !strings.HasPrefix(part, "<") && !strings.HasSuffix(part, ">") {
							finalName = part
							break
						}
					}
					if finalName == "" && len(parts) > 0 {
						finalName = parts[len(parts)-1]
					}
					if finalName != "" {
						name = finalName
					}
					players = append(players, Player{
						ID:        strconv.Itoa(i + 1),
						Name:      name,
						UniqueID:  "N/A",
						Connected: "N/A",
						Ping:      0,
						Loss:      0,
						State:     "online",
						Address:   "N/A",
					})
				}
				return players
			}
		}
	}
	return players
}

var mcVersionRegex = regexp.MustCompile(`1\.\d+(?:\.\d+)?`)

func ParseMinecraftVersion(raw string) string {
	match := mcVersionRegex.FindString(raw)
	if match != "" {
		return "Minecraft " + match
	}
	return "Minecraft Server"
}

type ColorTextSpan struct {
	Text   string
	Color  string
	Bold   bool
	Italic bool
}

// ParseColorCodes parses Minecraft color section signs (§) and standard ANSI escape color codes.
func ParseColorCodes(input string) []ColorTextSpan {
	var spans []ColorTextSpan
	var currentSpan ColorTextSpan

	var builder strings.Builder
	runes := []rune(input)

	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '§' && i+1 < len(runes) {
			next := runes[i+1]
			i++ // Skip code char

			if builder.Len() > 0 {
				currentSpan.Text = builder.String()
				spans = append(spans, currentSpan)
				builder.Reset()
			}

			switch next {
			case '0': currentSpan.Color = "#000000"
			case '1': currentSpan.Color = "#0000AA"
			case '2': currentSpan.Color = "#00AA00"
			case '3': currentSpan.Color = "#00AAAA"
			case '4': currentSpan.Color = "#AA0000"
			case '5': currentSpan.Color = "#AA00AA"
			case '6': currentSpan.Color = "#FFAA00"
			case '7': currentSpan.Color = "#AAAAAA"
			case '8': currentSpan.Color = "#555555"
			case '9': currentSpan.Color = "#5555FF"
			case 'a': currentSpan.Color = "#55FF55"
			case 'b': currentSpan.Color = "#55FFFF"
			case 'c': currentSpan.Color = "#FF5555"
			case 'd': currentSpan.Color = "#FF55FF"
			case 'e': currentSpan.Color = "#FFFF55"
			case 'f': currentSpan.Color = "#FFFFFF"
			case 'l': currentSpan.Bold = true
			case 'o': currentSpan.Italic = true
			case 'r':
				currentSpan.Color = ""
				currentSpan.Bold = false
				currentSpan.Italic = false
			}
			continue
		} else if r == '\x1b' && i+1 < len(runes) && runes[i+1] == '[' {
			j := i + 2
			for j < len(runes) && runes[j] != 'm' {
				j++
			}
			if j < len(runes) && runes[j] == 'm' {
				codeStr := string(runes[i+2 : j])
				i = j // Skip to 'm'

				if builder.Len() > 0 {
					currentSpan.Text = builder.String()
					spans = append(spans, currentSpan)
					builder.Reset()
				}

				codes := strings.Split(codeStr, ";")
				for _, c := range codes {
					switch c {
					case "0":
						currentSpan.Color = ""
						currentSpan.Bold = false
						currentSpan.Italic = false
					case "1":
						currentSpan.Bold = true
					case "3":
						currentSpan.Italic = true
					case "30": currentSpan.Color = "#000000"
					case "31": currentSpan.Color = "#FF5555"
					case "32": currentSpan.Color = "#55FF55"
					case "33": currentSpan.Color = "#FFFF55"
					case "34": currentSpan.Color = "#5555FF"
					case "35": currentSpan.Color = "#FF55FF"
					case "36": currentSpan.Color = "#55FFFF"
					case "37": currentSpan.Color = "#FFFFFF"
					}
				}
				continue
			}
		}
		builder.WriteRune(r)
	}

	if builder.Len() > 0 {
		currentSpan.Text = builder.String()
		spans = append(spans, currentSpan)
	}

	return spans
}
