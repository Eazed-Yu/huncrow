package colortheme

// Syntax entries are keyword, function, type, string, number, comment,
// punctuation, and field. ANSI entries follow the terminal's standard order.
var (
	githubLight = builtinPalette{
		base: "ffffff", chrome: "f6f8fa", elev: "ffffff", line: "d0d7de", guide: "d8dee4",
		text: "24292f", text2: "57606a", text3: "6e7781",
		accent: "0969da", accentText: "0969da", onAccent: "ffffff",
		syntax: "cf222e 8250df 953800 0a3069 0550ae 6e7781 24292f 116329",
		ansi: "24292f cf222e 116329 4d2d00 0969da 8250df 1b7c83 57606a " +
			"6e7781 a40e26 1a7f37 633c01 218bff a475f9 3192aa 8c959f",
	}
	githubDark = builtinPalette{
		base: "0d1117", chrome: "010409", elev: "161b22", line: "30363d", guide: "21262d",
		text: "e6edf3", text2: "9da7b3", text3: "7d8590",
		accent: "58a6ff", accentText: "79c0ff", onAccent: "0d1117",
		syntax: "ff7b72 d2a8ff f2cc60 a5d6ff 79c0ff 8b949e c9d1d9 7ee787",
		ansi: "484f58 ff7b72 3fb950 d29922 58a6ff bc8cff 39c5cf b1bac4 " +
			"6e7681 ffa198 56d364 e3b341 79c0ff d2a8ff 56d4dd f0f6fc",
	}

	catppuccinLatte = builtinPalette{
		base: "eff1f5", chrome: "e6e9ef", elev: "f5f6fa", line: "ccd0da", guide: "dce0e8",
		text: "4c4f69", text2: "5c5f77", text3: "6c6f85",
		accent: "8839ef", accentText: "752acb", onAccent: "ffffff",
		syntax: "8839ef 1e66f5 9b6400 407425 a94c13 6c6f85 5c5f77 16727c",
		ansi: "4c4f69 d20f39 407425 976000 1d56d7 8839ef 147681 6c6f85 " +
			"7c7f93 b8244c 4b832e a4710a 285edb 9249eb 188598 8c8fa1",
	}
	catppuccinMocha = builtinPalette{
		base: "1e1e2e", chrome: "181825", elev: "313244", line: "45475a", guide: "313244",
		text: "cdd6f4", text2: "bac2de", text3: "9399b2",
		accent: "cba6f7", accentText: "cba6f7", onAccent: "1e1e2e",
		syntax: "cba6f7 89b4fa f9e2af a6e3a1 fab387 9399b2 bac2de 94e2d5",
		ansi: "45475a f38ba8 a6e3a1 f9e2af 89b4fa f5c2e7 94e2d5 bac2de " +
			"585b70 f5a3b7 b9e8b5 fbeabc 9cc3ff f7d0ed a7eee2 cdd6f4",
	}

	tokyoNightDay = builtinPalette{
		base: "e1e2e7", chrome: "d5d6db", elev: "edeef2", line: "c4c8da", guide: "d0d3e0",
		text: "3760bf", text2: "41558b", text3: "596489",
		accent: "2a64b5", accentText: "254f98", onAccent: "ffffff",
		syntax: "7847bd 285aa8 00744f 485e30 965027 596489 41558b 007380",
		ansi: "343b58 9c3445 485e30 875a19 285aa8 7847bd 007380 596489 " +
			"6c769c c64359 577438 9e701f 306cc1 8952d0 128395 8088a6",
	}
	tokyoNightDark = builtinPalette{
		base: "1a1b26", chrome: "16161e", elev: "24283b", line: "343b58", guide: "292e42",
		text: "c0caf5", text2: "a9b1d6", text3: "818bab",
		accent: "7aa2f7", accentText: "9bbaff", onAccent: "1a1b26",
		syntax: "bb9af7 7aa2f7 2ac3de 9ece6a ff9e64 7984b5 89ddff 73daca",
		ansi: "414868 f7768e 9ece6a e0af68 7aa2f7 bb9af7 7dcfff a9b1d6 " +
			"565f89 ff8ea2 b2dc85 f1c481 9bbaff cbaaf8 9ae2ff c0caf5",
	}

	oneLight = builtinPalette{
		base: "fafafa", chrome: "f0f0f0", elev: "ffffff", line: "dbdbdc", guide: "e2e2e3",
		text: "383a42", text2: "565962", text3: "6c6f78",
		accent: "345ec7", accentText: "345ec7", onAccent: "ffffff",
		syntax: "a626a4 345ec7 986801 46772e 986801 6c6f78 0184bc e45649",
		ansi: "383a42 bc352e 46772e 8a600a 345ec7 a626a4 007394 565962 " +
			"6c6f78 d8423a 507f39 a07114 3c69da b63db4 0385a6 858790",
	}
	oneDarkPro = builtinPalette{
		base: "282c34", chrome: "21252b", elev: "2c313c", line: "3e4451", guide: "343a46",
		text: "abb2bf", text2: "9da5b4", text3: "818b9e",
		accent: "61afef", accentText: "82c1f7", onAccent: "282c34",
		syntax: "c678dd 61afef e5c07b 98c379 d19a66 818b9e 56b6c2 e06c75",
		ansi: "3c414c e06c75 98c379 e5c07b 61afef c678dd 56b6c2 abb2bf " +
			"5c6370 f08a92 b6d99c f3d291 82c1f7 d899ed 79d2da d7dae0",
	}

	gruvboxLight = builtinPalette{
		base: "fbf1c7", chrome: "f2e5bc", elev: "fffae8", line: "d5c4a1", guide: "ebdbb2",
		text: "3c3836", text2: "504945", text3: "6e6256",
		accent: "9d500e", accentText: "9d500e", onAccent: "fffaf0",
		syntax: "9d0006 79740e 8f3f71 4e641d af3a03 6e6256 504945 076678",
		ansi: "3c3836 9d0006 687019 8f5902 076678 8f3f71 386e5b 665c54 " +
			"7c6f64 cc241d 79740e a56a10 157d91 a25185 457d66 928374",
	}
	gruvboxDark = builtinPalette{
		base: "282828", chrome: "1d2021", elev: "3c3836", line: "504945", guide: "3f3935",
		text: "ebdbb2", text2: "d5c4a1", text3: "a89984",
		accent: "fabd2f", accentText: "fabd2f", onAccent: "282828",
		syntax: "fb4934 b8bb26 d3869b b8bb26 fe8019 a89984 a89984 83a598",
		ansi: "3c3836 cc241d 98971a d79921 458588 b16286 689d6a a89984 " +
			"928374 fb4934 b8bb26 fabd2f 83a598 d3869b 8ec07c ebdbb2",
	}

	solarizedLight = builtinPalette{
		base: "fdf6e3", chrome: "eee8d5", elev: "fffbef", line: "d8d2c0", guide: "e4decc",
		text: "4c6269", text2: "586e75", text3: "657b83",
		accent: "1866a2", accentText: "1866a2", onAccent: "ffffff",
		syntax: "1c756e 1866a2 7a6600 596d00 b14511 657b83 586e75 9d4379",
		ansi: "073642 b92d2a 596d00 7a6600 1866a2 a62163 1c756e 586e75 " +
			"657b83 cb4b16 697e00 8d7509 2174b6 b23775 27857c 839496",
	}
	solarizedDark = builtinPalette{
		base: "002b36", chrome: "00212a", elev: "073642", line: "1c4853", guide: "123c47",
		text: "93a1a1", text2: "839496", text3: "789299",
		accent: "2aa198", accentText: "53b9ad", onAccent: "00212a",
		syntax: "41b1a8 4ba3e1 d3ac46 b2bd3d db7548 789299 839496 d677aa",
		ansi: "073642 dc322f 859900 b58900 268bd2 d33682 2aa198 93a1a1 " +
			"657b83 e5614b a6b930 d3ac46 4ba3e1 d677aa 53b9ad fdf6e3",
	}

	rosePineDawn = builtinPalette{
		base: "faf4ed", chrome: "f2e9e1", elev: "fffaf3", line: "ded5cf", guide: "e8dfd8",
		text: "575279", text2: "696485", text3: "756e87",
		accent: "77558f", accentText: "77558f", onAccent: "ffffff",
		syntax: "77558f 286983 86611a 9d4e42 855b0d 756e87 696485 287078",
		ansi: "575279 b4637a 3d7070 855b0d 286983 77558f 287078 696485 " +
			"756e87 c36b84 478482 9a671b 347995 87669f 3d8188 9893a5",
	}
	rosePineDark = builtinPalette{
		base: "191724", chrome: "151320", elev: "26233a", line: "393552", guide: "2a273c",
		text: "e0def4", text2: "bcb8d1", text3: "908caa",
		accent: "c4a7e7", accentText: "c4a7e7", onAccent: "191724",
		syntax: "c4a7e7 9ccfd8 f6c177 eb9088 f6c177 908caa bcb8d1 9ccfd8",
		ansi: "393552 eb6f92 79aabc f6c177 6e9fbb c4a7e7 9ccfd8 e0def4 " +
			"6e6a86 f58daa 9ac0cc f8d49b 8fb9d3 d2b9ee b4e0e7 f2efff",
	}

	ayuLight = builtinPalette{
		base: "fafafa", chrome: "f3f4f5", elev: "ffffff", line: "e3e6e9", guide: "e9ebed",
		text: "575f66", text2: "626a72", text3: "717983",
		accent: "ff9940", accentText: "974606", onAccent: "271809",
		syntax: "a14d0b 9a5610 6e552c 52730a 9e4714 717983 626a72 206983",
		ansi: "414852 b92b46 52730a 8b610b 266eab 905cbc 187383 626a72 " +
			"717983 cf4160 638516 a36e14 347eba a16dc9 25869a 8a919b",
	}
	ayuMirage = builtinPalette{
		base: "1f2430", chrome: "1a1f29", elev: "272d38", line: "3f4654", guide: "343b48",
		text: "cccac2", text2: "aaaeb9", text3: "8a919e",
		accent: "ffcc66", accentText: "ffcc66", onAccent: "1f2430",
		syntax: "ffa759 ffd173 73d0ff d5ff80 dfbfff 8a919e f29e74 5ccfe6",
		ansi: "3f4654 f28779 bae67e ffd173 73d0ff d4bfff 5ccfe6 cccac2 " +
			"687185 fba397 ccf295 ffe0a1 97deff e2d1ff 80e0ed f3f4f5",
	}

	everforestLight = builtinPalette{
		base: "fdf6e3", chrome: "f3ead3", elev: "fff9ed", line: "ded6bf", guide: "e7dec8",
		text: "4f5b58", text2: "5f6b60", text3: "6b7467",
		accent: "4e6b17", accentText: "4e6b17", onAccent: "fdf6e3",
		syntax: "a83f46 4e6b17 87590c 477343 93563f 6b7467 5f6b60 3d7189",
		ansi: "4f5b58 a83f46 4e6b17 8a6019 3d7189 8e577c 397665 5f6b60 " +
			"6b7467 bf5058 5a7925 9d6f22 497f95 a1698e 4c8474 8a9082",
	}
	everforestDark = builtinPalette{
		base: "2d353b", chrome: "272e33", elev: "343f44", line: "455157", guide: "3d484d",
		text: "d3c6aa", text2: "b4b4a5", text3: "9da9a0",
		accent: "a7c080", accentText: "a7c080", onAccent: "2d353b",
		syntax: "e67e80 a7c080 dbbc7f a7c080 d699b6 9da9a0 83c092 7fbbb3",
		ansi: "3d484d e67e80 a7c080 dbbc7f 7fbbb3 d699b6 83c092 d3c6aa " +
			"657d78 f1989a bad391 e9cc96 99ccc4 e0aec6 9dd3af e3d6bb",
	}

	vitesseLight = builtinPalette{
		base: "ffffff", chrome: "f8f8f8", elev: "ffffff", line: "e1e1df", guide: "ecece9",
		text: "393a34", text2: "575951", text3: "6b6f65",
		accent: "1e754f", accentText: "1e754f", onAccent: "ffffff",
		syntax: "1e754f 2e765f 305d88 a14614 25599e 6b6f65 575951 8a4966",
		ansi: "393a34 ab4742 1e754f 8b6416 305d88 8a4966 227378 575951 " +
			"6b6f65 c65b54 2c855f 9e7427 3d6e9a 9e5c79 32868b 85887d",
	}
	vitesseDark = builtinPalette{
		base: "121212", chrome: "0d0d0d", elev: "1c1c1c", line: "30302e", guide: "242423",
		text: "dbd7ca", text2: "aba99a", text3: "858578",
		accent: "4d9375", accentText: "6da98c", onAccent: "121212",
		syntax: "5ca88a 80a665 8ea9e0 c98a7d 8ea9e0 858578 aba99a d18faa",
		ansi: "393a34 cb7676 5ca88a d2a66c 8ea9e0 d18faa 6baeb3 b5b1a4 " +
			"64645e df8e8b 80bda0 e1b97f a7bce8 dfa8bf 88c3c7 dbd7ca",
	}

	dracula = builtinPalette{
		base: "282a36", chrome: "21222c", elev: "343746", line: "44475a", guide: "383a4a",
		text: "f8f8f2", text2: "d7d8ea", text3: "a0a9cc",
		accent: "bd93f9", accentText: "bd93f9", onAccent: "282a36",
		syntax: "ff79c6 50fa7b 8be9fd f1fa8c bd93f9 8995c4 f8f8f2 8be9fd",
		ansi: "44475a ff5555 50fa7b f1fa8c bd93f9 ff79c6 8be9fd f8f8f2 " +
			"6272a4 ff6e6e 69ff94 ffffaa d6acff ff92df a4ffff ffffff",
	}

	nord = builtinPalette{
		base: "2e3440", chrome: "292e39", elev: "3b4252", line: "4c566a", guide: "434c5e",
		text: "eceff4", text2: "d8dee9", text3: "a0a9b8",
		accent: "88c0d0", accentText: "88c0d0", onAccent: "2e3440",
		syntax: "81a1c1 88c0d0 8fbcbb a3be8c b48ead 8996ad d8dee9 8fbcbb",
		ansi: "3b4252 bf616a a3be8c ebcb8b 81a1c1 b48ead 88c0d0 e5e9f0 " +
			"4c566a d27881 b6cc9f f2dba5 9db6d1 c5a6bf 8fbcbb eceff4",
	}

	monokaiPro = builtinPalette{
		base: "2d2a2e", chrome: "221f22", elev: "383539", line: "49444a", guide: "403b41",
		text: "fcfcfa", text2: "c1bfc0", text3: "a29a9d",
		accent: "ffd866", accentText: "ffd866", onAccent: "2d2a2e",
		syntax: "ff6188 a9dc76 78dce8 ffd866 ab9df2 a29a9d fcfcfa fc9867",
		ansi: "403e41 ff6188 a9dc76 ffd866 78dce8 ab9df2 fc9867 fcfcfa " +
			"727072 ff84a3 bde591 ffe08a 99e6ed c0b3f7 ffaf89 ffffff",
	}

	kanagawa = builtinPalette{
		base: "1f1f28", chrome: "16161d", elev: "2a2a37", line: "363646", guide: "2d2d3d",
		text: "dcd7ba", text2: "c8c093", text3: "9c9a89",
		accent: "7e9cd8", accentText: "a3b9e4", onAccent: "1f1f28",
		syntax: "957fb8 7e9cd8 7aa89f 98bb6c d27e99 9c9a89 9cabca e6c384",
		ansi: "363646 c34043 76946a c0a36e 7e9cd8 957fb8 6a9589 c8c093 " +
			"727169 e82424 98bb6c e6c384 a3b9e4 938aa9 7aa89f dcd7ba",
	}

	nightOwl = builtinPalette{
		base: "011627", chrome: "01111d", elev: "0b2942", line: "1d3b53", guide: "183248",
		text: "d6deeb", text2: "a9bad2", text3: "8095b2",
		accent: "82aaff", accentText: "a3bcff", onAccent: "011627",
		syntax: "c792ea 82aaff ffcb8b ecc48d f78c6c 8095b2 7fdbca addb67",
		ansi: "234d70 ef5350 22da6e addb67 82aaff c792ea 7fdbca d6deeb " +
			"5c7390 ff7070 52ed8f d2eaa0 a3bcff d9a8f6 9aeade f2f6fa",
	}

	quietLight = builtinPalette{
		base: "f5f5f5", chrome: "ededf5", elev: "ffffff", line: "d9d9e7", guide: "e3e3eb",
		text: "333333", text2: "53535a", text3: "6d6d77",
		accent: "6c4c9e", accentText: "6c4c9e", onAccent: "ffffff",
		syntax: "6c4c9e 4b6485 853b6b 436a20 9d402b 6d6d77 53535a 285d73",
		ansi: "333333 b83232 436a20 845717 365b91 6c4c9e 285d73 53535a " +
			"6d6d77 c74a40 54822c 9a6a22 4b73a8 825bb1 3b7387 8b8b96",
	}
)
