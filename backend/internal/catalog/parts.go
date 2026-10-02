// Code generated from the Beyblade X wiki's Takara Tomy release lists, plus
// Category:Ratchet-Integrated Bits (SPEC R7.2, D49).
// DO NOT EDIT: re-generate rather than hand-patching names.

package catalog

import "github.com/mahdiwafi/beytenzorg/backend/internal/domain"

// beybladeXCatalog is every Takara Tomy part the app ships with, grouped by the
// slot it fills. Hasbro-only parts are excluded, and names are the Takara Tomy
// ones, because those are what the product codes and the community use.
var beybladeXCatalog = []struct {
	Type  domain.PartType
	Names []string
}{
	{domain.PartTypeBlade, []string{
		"AeroPegasus", "BearScratch", "BlackShell", "Captain America", "Chewbacca", "ClockMirage",
		"CobaltDragoon", "CobaltDrake", "CrabClamp", "CrimsonGaruda", "CrocoCrunch", "CyclopsEye",
		"Darth Vader", "DracielShield", "DragoonStorm", "DranBuster", "DranDagger", "DranStrike",
		"DranSword", "DranzerSpiral", "DrigerSlash", "General Grievous", "GhostCircle", "Gill Shark",
		"GoatTackle", "GolemRock", "Green Goblin", "HeavensRing", "HellsChain", "HellsHammer",
		"HellsScythe", "ImpactDrake", "Iron Man", "KnightLance", "KnightMail", "KnightShield",
		"LeonClaw", "LeonCrest", "Lightning L-Drago (Rapid-Hit Type)", "Lightning L-Drago (Upper Type)",
		"Luke Skywalker", "LusterDragoon", "MammothTusk", "Megatron", "MeteorDragoon", "Miles Morales",
		"Moff Gideon", "MummyCurse", "Obi-Wan Kenobi", "Optimus Primal", "Optimus Prime",
		"OrochiCluster", "PhoenixFeather", "PhoenixRudder", "PhoenixWing", "Red Hulk", "RhinoHorn",
		"Rock Leone", "SamuraiCalibur", "SamuraiSaber", "SamuraiSteel", "ScorpioSpear", "SharkEdge",
		"SharkScale", "ShelterDrake", "ShinobiKnife", "ShinobiShadow", "SiegSuperion", "SilverWolf",
		"SphinxCowl", "Spider-Man", "Starscream", "StormPegasis", "StormSpriggan", "Stormtrooper",
		"Talon Ptera", "Thanos", "The Mandalorian", "TriceraPress", "TriceraSpiky", "Trypio",
		"TyrannoBeat", "TyrannoRoar", "UnicornSting", "Venom", "VictoryValkyrie", "VikingHack",
		"ViperTail", "WeissTiger", "WhaleWave", "WizardArrow", "WizardRod", "WyvernGale", "WyvernHover",
		"XenoXcalibur",
	}},
	{domain.PartTypeRatchet, []string{
		"0-60", "0-70", "0-80", "1-50", "1-60", "1-70", "1-80", "2-60", "2-70", "2-80", "3-60", "3-70",
		"3-80", "3-85", "4-50", "4-55", "4-60", "4-70", "4-80", "5-50", "5-60", "5-70", "5-80", "6-60",
		"6-70", "6-80", "7-55", "7-60", "7-70", "7-80", "8-70", "8-80", "9-60", "9-65", "9-70", "9-80",
		"M-85",
	}},
	{domain.PartTypeBit, []string{
		"Accel", "Ball", "Bound Spike", "Cyclone", "Disk Ball", "Disk Spike", "Dot", "Elevate", "Flat",
		"Free Ball", "Free Flat", "Gear Ball", "Gear Flat", "Gear Needle", "Gear Point", "Gear Rush",
		"Gear Unite", "Glide", "Hexa", "High Needle", "High Taper", "Ignition", "Jolt", "Kick", "Level",
		"Low Cyclone", "Low Flat", "Low Orb", "Low Point", "Low Rush", "Merge", "Metal Needle", "Narrow",
		"Needle", "Orb", "Point", "Quake", "Rubber Accel", "Rush", "Spike", "Taper", "Trans Kick",
		"Trans Point", "Under Flat", "Under Needle", "Unite", "Vortex", "Wall Ball", "Wall Wedge",
		"Wedge", "Yielding", "Zap",
	}},
	{domain.PartTypeChip, []string{
		"Bahamut", "Brachio", "Bucks", "Cerberus", "Croco", "Drake", "Dran", "Emperor", "Eva", "Fox",
		"Hells", "Hornet", "Kid", "Knight", "Kraken", "Leon", "Pegasus", "Perseus", "Phoenix", "Ragna",
		"Rhino", "Sol", "Tiga", "Unicorn", "Valkyrie", "Whale", "Wizard", "Wolf",
	}},
	{domain.PartTypeMetalBlade, []string{
		"Blitz", "Delta", "Fortress", "Rage", "Tread", "Whip",
	}},
	{domain.PartTypeMainBlade, []string{
		"Antlers", "Arc", "Blast", "Brave", "Brush", "Dark", "Eclipse", "Fang", "Flame", "Flare", "Fort",
		"Hunt", "Might", "Reaper", "Volt", "Wriggle",
	}},
	{domain.PartTypeOverBlade, []string{
		"Break", "Flow", "Guard", "Outer", "Peak", "Tough",
	}},
	{domain.PartTypeAssistBlade, []string{
		"Assault", "Bumper", "Charge", "Dual", "Erase", "Free", "Gravity", "Heavy", "Jaggy", "Knuckle",
		"Massive", "Odd", "Quell", "Round", "Slash", "Turn", "Vertical", "Wheel", "Zillion",
	}},
	{domain.PartTypeRatchetBit, []string{
		"Operate", "Turbo",
	}},
	{domain.PartTypeRatchetBlade, []string{
		"BulletGriffon", "Cutter Shinobi", "GloryValkyrie", "HellsNether", "Rampart Aegis",
		"Valor Bison",
	}},
}

// bitAbbr maps a Bit name to the letter(s) it is written as in a product code
// (Flat is F, Low Orb is LO). Used to show parts the way boxes and players do.
var bitAbbr = map[string]string{
	"Accel":        "A",
	"Ball":         "B",
	"Bound Spike":  "BS",
	"Cyclone":      "C",
	"Disk Ball":    "DB",
	"Disk Spike":   "DS",
	"Dot":          "D",
	"Elevate":      "E",
	"Flat":         "F",
	"Free Ball":    "FB",
	"Free Flat":    "FF",
	"Gear Ball":    "GB",
	"Gear Flat":    "GF",
	"Gear Needle":  "GN",
	"Gear Point":   "GP",
	"Gear Rush":    "GR",
	"Gear Unite":   "GU",
	"Glide":        "G",
	"Hexa":         "H",
	"High Needle":  "HN",
	"High Taper":   "HT",
	"Ignition":     "I",
	"Jolt":         "J",
	"Kick":         "K",
	"Level":        "L",
	"Low Cyclone":  "LC",
	"Low Flat":     "LF",
	"Low Orb":      "LO",
	"Operate":      "Op",
	"Turbo":        "Tr",
	"Low Point":    "LP",
	"Low Rush":     "LR",
	"Merge":        "M",
	"Metal Needle": "MN",
	"Narrow":       "Nr",
	"Needle":       "N",
	"Orb":          "O",
	"Point":        "P",
	"Quake":        "Q",
	"Rubber Accel": "RA",
	"Rush":         "R",
	"Spike":        "S",
	"Taper":        "T",
	"Trans Kick":   "TK",
	"Trans Point":  "TP",
	"Under Flat":   "UF",
	"Under Needle": "UN",
	"Unite":        "U",
	"Vortex":       "V",
	"Wall Ball":    "WB",
	"Wall Wedge":   "WW",
	"Wedge":        "W",
	"Yielding":     "Y",
	"Zap":          "Z",
}
