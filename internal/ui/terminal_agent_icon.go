package ui

import (
	"image/color"
	"strings"
	"unicode"

	"github.com/dyike/keel/ui/theme"
)

// programIconColor returns a recognizable brand tint for coding agents,
// editors, languages, and remote OS icons, tuned for both light and dark UI.
func programIconColor(sym string, fallback color.NRGBA, active, dark bool) color.NRGBA {
	pick := func(lightHex, darkHex uint32) color.NRGBA {
		c := theme.RGB(lightHex)
		if dark {
			c = theme.RGB(darkHex)
		}
		if !active {
			c.A = 205
		}
		return c
	}
	switch sym {
	case "agent-claude":
		return pick(0xD97757, 0xE88B6B)
	case "lang-node":
		return pick(0x5FA04E, 0x74C365)
	case "lang-bun":
		return pick(0xC88A4B, 0xFBF0DF)
	case "lang-go":
		return pick(0x00ADD8, 0x29BEB0)
	case "lang-rust":
		return pick(0xCE422B, 0xF76C4E)
	case "tool-git":
		return pick(0xF05032, 0xF46B50)
	case "os-windows":
		return pick(0x0078D4, 0x4CC2FF)
	default:
		// OpenAI Codex, OpenCode, Apple, Linux, and plain terminals use
		// native monochrome ink; multi-color brands (Antigravity, Pi, Gemini,
		// Neovim, Python) render via OriginalColors(true) in multiColorIcons.
		return fallback
	}
}

// terminalTabIcon detects a running coding agent, editor, runtime, or tool
// from an SSH terminal's window title so both desktop and mobile tabs can
// distinguish live programs from ordinary shells at a glance.
func terminalTabIcon(rawTitle string) string {
	cleaned, _ := terminalTabActivity(rawTitle)
	lower := strings.ToLower(cleaned)
	if lower == "" {
		return ""
	}
	if strings.Contains(lower, "antigravity") || hasTitleToken(lower, "agy") {
		return "agent-agy"
	}
	if strings.Contains(lower, "codex") || strings.Contains(lower, "openai") {
		return "agent-codex"
	}
	if strings.Contains(lower, "claude") {
		return "agent-claude"
	}
	if strings.HasPrefix(cleaned, "π ") || strings.HasPrefix(cleaned, "π-") || strings.HasPrefix(cleaned, "π·") || hasTitleToken(lower, "pi") {
		return "agent-pi"
	}
	if strings.Contains(lower, "opencode") {
		return "agent-opencode"
	}
	if strings.Contains(lower, "gemini") {
		return "agent-gemini"
	}
	for _, editor := range []string{"nvim", "neovim", "vim", "vi"} {
		if hasTitleToken(lower, editor) {
			return "lang-neovim"
		}
	}
	for _, py := range []string{"python", "python3", "ipython", "pytest", "uv", "poetry"} {
		if hasTitleToken(lower, py) {
			return "lang-python"
		}
	}
	for _, bun := range []string{"bun", "bunx"} {
		if hasTitleToken(lower, bun) {
			return "lang-bun"
		}
	}
	for _, node := range []string{"node", "nodejs", "npm", "pnpm", "yarn", "tsx", "deno"} {
		if hasTitleToken(lower, node) {
			return "lang-node"
		}
	}
	for _, goCmd := range []string{"go", "golang", "dlv"} {
		if hasTitleToken(lower, goCmd) {
			return "lang-go"
		}
	}
	for _, rustCmd := range []string{"cargo", "rustc", "rustup", "rust"} {
		if hasTitleToken(lower, rustCmd) {
			return "lang-rust"
		}
	}
	for _, gitCmd := range []string{"lazygit", "git", "tig", "gitui"} {
		if hasTitleToken(lower, gitCmd) {
			return "tool-git"
		}
	}
	for _, editor := range []string{"helix", "hx", "emacs", "nano", "aider", "cursor"} {
		if hasTitleToken(lower, editor) {
			return "agent-code"
		}
	}
	return ""
}

// terminalScreenAgentIcon detects coding agents and editors (such as
// Antigravity CLI, OpenAI Codex, Claude Code, Pi, and Neovim, which often
// leave the OSC title as the shell prompt or working directory name) from the
// visible terminal text.
func terminalScreenAgentIcon(screenText string) string {
	lower := strings.ToLower(screenText)
	if lower == "" {
		return ""
	}
	if strings.Contains(lower, "openai codex") || (strings.Contains(lower, "codex") && (strings.Contains(lower, "context left") || strings.Contains(lower, "for shortcuts"))) {
		return "agent-codex"
	}
	if strings.Contains(lower, "antigravity cli") {
		return "agent-agy"
	}
	if strings.Contains(lower, "claude code") || (strings.Contains(lower, "claude") && strings.Contains(lower, "shift+tab")) {
		return "agent-claude"
	}
	if strings.Contains(lower, "https://pi.dev") || strings.Contains(lower, "pi can explain") || strings.Contains(lower, "run pi update") {
		return "agent-pi"
	}
	if strings.Contains(lower, "opencode") && strings.Contains(lower, "tab") {
		return "agent-opencode"
	}
	if strings.Contains(lower, "gemini cli") || (strings.Contains(lower, "gemini") && strings.Contains(lower, "/help")) {
		return "agent-gemini"
	}
	if strings.Contains(lower, "nvim ") || strings.Contains(lower, "-- insert --") || strings.Contains(lower, "-- normal --") || strings.Contains(lower, "-- visual --") {
		return "lang-neovim"
	}
	return ""
}

func screenEndsWithShellPrompt(screenText string) bool {
	lines := strings.Split(screenText, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "➜") || strings.HasPrefix(line, "❯") {
			return true
		}
		if strings.Contains(line, "@") && (strings.HasSuffix(line, "$") || strings.HasSuffix(line, "%") || strings.HasSuffix(line, "#") || strings.HasSuffix(line, "➜") || strings.HasSuffix(line, "❯")) {
			return true
		}
		return false
	}
	return false
}

func isShellPromptTitle(rawTitle string) bool {
	cleaned, _ := terminalTabActivity(rawTitle)
	lower := strings.ToLower(strings.TrimSpace(cleaned))
	if lower == "" {
		return false
	}
	if at := strings.IndexByte(lower, '@'); at > 0 && strings.IndexByte(lower[at:], ':') > 0 {
		return true
	}
	for _, shell := range []string{"zsh", "bash", "fish", "sh", "tcsh", "ksh", "nu", "pwsh"} {
		if lower == shell || strings.HasPrefix(lower, shell+" ") {
			return true
		}
	}
	return false
}

// sessionAgentIcon resolves the active coding agent, editor, or runtime icon
// for an SSH session using OSC titles (both cached metadata and live terminal
// title) and visible terminal text, clearing back to the plain terminal icon
// when the session returns to a shell prompt.
func (s *sessionView) sessionAgentIcon(rawTitle string) string {
	if s == nil || s.connecting || s.sshEnded != "" {
		return ""
	}
	if sym := terminalTabIcon(rawTitle); sym != "" {
		s.detectedAgent = sym
		return sym
	}
	liveTitle := ""
	if s.terminal != nil {
		liveTitle, _ = s.terminal.Details()
		if sym := terminalTabIcon(liveTitle); sym != "" {
			s.detectedAgent = sym
			return sym
		}
	}
	if s.terminalView != nil && s.terminalView.semanticText != "" {
		if screenEndsWithShellPrompt(s.terminalView.semanticText) {
			s.detectedAgent = ""
			return ""
		}
		if sym := terminalScreenAgentIcon(s.terminalView.semanticText); sym != "" {
			s.detectedAgent = sym
			return sym
		}
	}
	if isShellPromptTitle(rawTitle) || isShellPromptTitle(liveTitle) {
		s.detectedAgent = ""
		return ""
	}
	return s.detectedAgent
}

func hasTitleToken(lower, token string) bool {
	for _, field := range strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if field == token {
			return true
		}
	}
	return false
}
