package main

import (
	"sort"
	"strings"
)

var mcCommands = []string{
	"ban", "ban-ip", "banlist", "clear", "clone", "deop", "difficulty",
	"effect", "enchant", "execute", "experience", "fill", "forcecontents",
	"function", "gamemode", "gamerule", "give", "help", "kick", "kill",
	"list", "locate", "loot", "me", "msg", "op", "pardon", "pardon-ip",
	"particle", "playsound", "publish", "recipe", "reload", "save-all",
	"save-off", "save-on", "say", "schedule", "scoreboard", "seed",
	"setblock", "setidletimeout", "setworldspawn", "spawnpoint", "spectate",
	"spreadplayers", "stop", "stopsound", "summon", "tag", "team",
	"teammsg", "teleport", "tell", "tellraw", "time", "title", "tm",
	"tp", "trigger", "weather", "whitelist", "worldborder", "xp",
}

var mcSubcommands = map[string][]string{
	"gamemode":   {"survival", "creative", "adventure", "spectator"},
	"difficulty": {"peaceful", "easy", "normal", "hard"},
	"weather":    {"clear", "rain", "thunder"},
	"time":       {"set", "add", "query"},
	"whitelist":  {"add", "remove", "list", "on", "off", "reload"},
	"gamerule": {
		"announceAdvancements", "commandBlockOutput", "disableElytraMovementCheck",
		"disableRaids", "doDifficultyLock", "doDaylightCycle", "doEntityDrops",
		"doFireTick", "doInsomnia", "doImmediateRespawn", "doLimitedCrafting",
		"doMobLoot", "doMobSpawning", "doPatrolSpawning", "doTileDrops",
		"doTraderSpawning", "doWeatherCycle", "drowningDamage", "fallDamage",
		"fireDamage", "freezeDamage", "forgiveDeadPlayers", "keepInventory",
		"logAdminCommands", "maxCommandChainLength", "maxEntityCramming",
		"mobGriefing", "naturalRegeneration", "playersSleepingPercentage",
		"randomTickSpeed", "reducedDebugInfo", "sendCommandFeedback",
		"showDeathMessages", "spawnRadius", "spectatorsGenerateChunks",
		"universalAnger",
	},
}

var playerExpectCommands = map[string]bool{
	"ban": true, "ban-ip": true, "deop": true, "give": true, "kick": true,
	"msg": true, "op": true, "pardon": true, "pardon-ip": true,
	"tell": true, "tellraw": true, "tp": true, "teleport": true, "w": true,
}

// GetMinecraftSuggestions takes the current command input line and matches suggestions dynamically
// across multi-positional parameters.
func GetMinecraftSuggestions(input string, onlinePlayers []string, cfg *Config) ([]string, string) {
	inputTrim := strings.TrimLeft(input, " /")
	if inputTrim == "" {
		return nil, ""
	}

	parts := strings.Split(input, " ")
	argIdx := len(parts) - 1 // 0-based word index

	// Case A: Autocompleting main command name
	if argIdx == 0 {
		prefix := parts[0]
		var matches []string
		for _, cmd := range mcCommands {
			if strings.HasPrefix(cmd, prefix) {
				matches = append(matches, cmd)
			}
		}
		if len(matches) > 0 {
			if cfg != nil && cfg.CommandFrequencies != nil {
				sort.Slice(matches, func(i, j int) bool {
					freqI := cfg.CommandFrequencies[strings.ToLower(matches[i])]
					freqJ := cfg.CommandFrequencies[strings.ToLower(matches[j])]
					if freqI != freqJ {
						return freqI > freqJ
					}
					return matches[i] < matches[j]
				})
			}
			return matches, matches[0]
		}
		return nil, ""
	}

	mainCmd := parts[0]
	mainCmd = strings.TrimPrefix(mainCmd, "/")

	// We are completing arguments (argIdx >= 1)
	prefix := parts[argIdx]
	var subList []string

	// Determine matching list based on command and argument index position
	switch mainCmd {
	case "gamemode":
		if argIdx == 1 {
			subList = mcSubcommands["gamemode"]
		} else if argIdx == 2 {
			subList = append([]string{"@a", "@p", "@r", "@s"}, onlinePlayers...)
		}
	case "difficulty":
		if argIdx == 1 {
			subList = mcSubcommands["difficulty"]
		}
	case "weather":
		if argIdx == 1 {
			subList = mcSubcommands["weather"]
		}
	case "time":
		if argIdx == 1 {
			subList = mcSubcommands["time"]
		} else if argIdx == 2 && parts[1] == "set" {
			subList = []string{"day", "night", "noon", "midnight", "0", "1000", "6000", "12000", "18000"}
		}
	case "whitelist":
		if argIdx == 1 {
			subList = mcSubcommands["whitelist"]
		} else if argIdx == 2 && (parts[1] == "add" || parts[1] == "remove") {
			subList = onlinePlayers
		}
	case "gamerule":
		if argIdx == 1 {
			subList = mcSubcommands["gamerule"]
		} else if argIdx == 2 {
			subList = []string{"true", "false"}
		}
	case "give":
		if argIdx == 1 {
			subList = append([]string{"@a", "@p", "@r", "@s"}, onlinePlayers...)
		} else if argIdx == 2 {
			if cfg != nil && cfg.EnableMinecraftRegistry {
				subList = getExtendedItemsList()
			} else {
				subList = []string{"diamond", "iron_ingot", "gold_ingot", "emerald", "coal", "cobblestone", "oak_planks", "apple", "bread"}
			}
		} else if argIdx == 3 {
			subList = []string{"1", "64", "10"}
		}
	case "tp", "teleport":
		if argIdx == 1 || argIdx == 2 {
			subList = append([]string{"@a", "@p", "@r", "@s"}, onlinePlayers...)
		}
	default:
		// Fallback for standard commands expecting players as 1st argument (index 1)
		if playerExpectCommands[mainCmd] && argIdx == 1 {
			subList = append([]string{"@a", "@p", "@r", "@s"}, onlinePlayers...)
		}
	}

	// Filter matching suggestions case-insensitively
	if len(subList) > 0 {
		var matches []string
		prefixLower := strings.ToLower(prefix)
		for _, sub := range subList {
			if strings.HasPrefix(strings.ToLower(sub), prefixLower) {
				matches = append(matches, sub)
			}
		}
		if len(matches) > 0 {
			if cfg != nil && cfg.CommandFrequencies != nil {
				sort.Slice(matches, func(i, j int) bool {
					freqI := cfg.CommandFrequencies[strings.ToLower(matches[i])]
					freqJ := cfg.CommandFrequencies[strings.ToLower(matches[j])]
					if freqI != freqJ {
						return freqI > freqJ
					}
					return matches[i] < matches[j]
				})
			}
			completed := CompleteCommand(input, matches[0])
			return matches, completed
		}
	}

	return nil, ""
}

// CompleteCommand replaces the last word being typed with the completed suggestion.
func CompleteCommand(input string, suggestion string) string {
	parts := strings.Split(input, " ")
	if len(parts) == 0 {
		return suggestion + " "
	}
	parts[len(parts)-1] = suggestion
	return strings.Join(parts, " ") + " "
}

// GetGhostSuffix extracts the remaining characters of a suggestion that are not yet typed (case-insensitive).
func GetGhostSuffix(inputVal string, suggestion string) string {
	parts := strings.Split(inputVal, " ")
	if len(parts) == 0 {
		return ""
	}
	lastWord := parts[len(parts)-1]
	lastWordLower := strings.ToLower(lastWord)
	sugLower := strings.ToLower(suggestion)
	if strings.HasPrefix(sugLower, lastWordLower) {
		return suggestion[len(lastWord):]
	}
	return ""
}

func getExtendedItemsList() []string {
	return []string{
		// Blocks
		"stone", "granite", "polished_granite", "diorite", "polished_diorite", "andesite", "polished_andesite",
		"grass_block", "dirt", "coarse_dirt", "podzol", "cobblestone", "oak_planks", "spruce_planks", "birch_planks",
		"jungle_planks", "acacia_planks", "dark_oak_planks", "mangrove_planks", "cherry_planks", "bamboo_planks",
		"sand", "red_sand", "gravel", "coal_ore", "deepslate_coal_ore", "iron_ore", "deepslate_iron_ore", "copper_ore",
		"deepslate_copper_ore", "gold_ore", "deepslate_gold_ore", "redstone_ore", "deepslate_redstone_ore", "emerald_ore",
		"deepslate_emerald_ore", "lapis_ore", "deepslate_lapis_ore", "diamond_ore", "deepslate_diamond_ore", "nether_gold_ore",
		"nether_quartz_ore", "ancient_debris", "coal_block", "raw_iron_block", "raw_copper_block", "raw_gold_block",
		"amethyst_block", "budding_amethyst", "iron_block", "copper_block", "exposed_copper", "weathered_copper",
		"oxidized_copper", "cut_copper", "exposed_cut_copper", "weathered_cut_copper", "oxidized_cut_copper", "waxed_copper_block",
		"gold_block", "diamond_block", "netherite_block", "oak_log", "spruce_log", "birch_log", "jungle_log", "acacia_log",
		"dark_oak_log", "glass", "tinted_glass", "obsidian", "crying_obsidian", "glowstone", "sea_lantern", "magma_block",
		"soul_sand", "soul_soil", "basalt", "end_stone", "purpur_block", "prismarine", "prismarine_bricks", "dark_prismarine",

		// Items
		"coal", "charcoal", "raw_iron", "raw_copper", "raw_gold", "iron_ingot", "copper_ingot", "gold_ingot", "netherite_scrap",
		"netherite_ingot", "diamond", "emerald", "lapis_lazuli", "quartz", "amethyst_shard", "stick", "flint", "clay_ball",
		"brick", "nether_brick", "paper", "book", "slime_ball", "magma_cream", "ender_pearl", "ender_eye", "blaze_rod",
		"blaze_powder", "ghast_tear", "shulker_shell", "totem_of_undying", "elytra", "heart_of_the_sea", "nautilus_shell",
		"saddle", "golden_carrot", "glistering_melon_slice", "golden_apple", "enchanted_golden_apple",

		// Tools & Weapons & Armor
		"wooden_sword", "wooden_shovel", "wooden_pickaxe", "wooden_axe", "wooden_hoe", "stone_sword", "stone_shovel",
		"stone_pickaxe", "stone_axe", "stone_hoe", "iron_sword", "iron_shovel", "iron_pickaxe", "iron_axe", "iron_hoe",
		"golden_sword", "golden_shovel", "golden_pickaxe", "golden_axe", "golden_hoe", "diamond_sword", "diamond_pickaxe",
		"diamond_axe", "diamond_hoe", "netherite_sword", "netherite_pickaxe", "netherite_axe", "netherite_hoe",
		"bow", "crossbow", "arrow", "trident", "shield",
		"leather_helmet", "leather_chestplate", "leather_leggings", "leather_boots",
		"iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots",
		"golden_helmet", "golden_chestplate", "golden_leggings", "golden_boots",
		"diamond_helmet", "diamond_chestplate", "diamond_leggings", "diamond_boots",
		"netherite_helmet", "netherite_chestplate", "netherite_leggings", "netherite_boots",

		// Food & Potions
		"apple", "bread", "porkchop", "cooked_porkchop", "beef", "cooked_beef", "chicken", "cooked_chicken",
		"mutton", "cooked_mutton", "rabbit", "cooked_rabbit", "salmon", "cooked_salmon", "cod", "cooked_cod",
		"cookie", "melon_slice", "pumpkin_pie", "sweet_berries", "glow_berries", "potion", "splash_potion",
		"lingering_potion", "milk_bucket", "water_bucket", "lava_bucket", "powder_snow_bucket",
	}
}
