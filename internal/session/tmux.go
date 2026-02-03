// Package session handles tmux detection and session management.
package session

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// TmuxWarning contains the warning message shown when not in tmux.
const TmuxWarning = `
⚠  WARNING: You are not running inside a tmux/screen session!
   Long transfers may be interrupted if your SSH connection drops.

   Recommended: Run this transfer inside tmux:

   1. Start a new tmux session:
      $ tmux new -s wormhole-transfer

   2. Run your transfer command inside tmux

   3. Detach anytime with: Ctrl+B, then D

   4. Reattach later with:
      $ tmux attach -t wormhole-transfer

   5. After transfer completes, exit tmux:
      $ exit

`

// IsInTmux checks if the current process is running inside a tmux session.
func IsInTmux() bool {
	// Check TMUX environment variable
	if os.Getenv("TMUX") != "" {
		return true
	}
	// Check TERM for screen (also works)
	term := os.Getenv("TERM")
	if strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux") {
		return true
	}
	return false
}

// IsInScreen checks if running inside a GNU screen session.
func IsInScreen() bool {
	return os.Getenv("STY") != ""
}

// IsInTerminalMultiplexer checks if running in tmux or screen.
func IsInTerminalMultiplexer() bool {
	return IsInTmux() || IsInScreen()
}

// CheckAndWarn checks for tmux/screen and displays a warning if not present.
// Returns true if the user wants to continue, false if they want to abort.
func CheckAndWarn(skipCheck bool) bool {
	if skipCheck {
		return true
	}

	if IsInTerminalMultiplexer() {
		fmt.Println("✓ Running inside tmux/screen session")
		return true
	}

	// Not in tmux/screen - show warning
	fmt.Print(TmuxWarning)
	fmt.Print("   Continue without tmux? [y/N]: ")

	reader := bufio.NewReader(os.Stdin)
	response, _ := reader.ReadString('\n')
	response = strings.TrimSpace(strings.ToLower(response))

	return response == "y" || response == "yes"
}

// GetSessionName returns the current tmux/screen session name if available.
func GetSessionName() string {
	// Try tmux first
	if tmux := os.Getenv("TMUX"); tmux != "" {
		// TMUX format: /tmp/tmux-1000/default,12345,0
		parts := strings.Split(tmux, ",")
		if len(parts) > 0 {
			pathParts := strings.Split(parts[0], "/")
			if len(pathParts) > 0 {
				return pathParts[len(pathParts)-1]
			}
		}
		return "tmux"
	}

	// Try screen
	if sty := os.Getenv("STY"); sty != "" {
		// STY format: 12345.session_name
		parts := strings.SplitN(sty, ".", 2)
		if len(parts) > 1 {
			return parts[1]
		}
		return sty
	}

	return ""
}
