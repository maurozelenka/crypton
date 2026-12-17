package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// openDesktopWindow launches Crypton in a standalone Chromium/Edge app window
// (no address bar, no browser tabs) when available, falling back to the OS
// default browser.
func openDesktopWindow(url string) {
	if os.Getenv("CRYPTON_NO_OPEN") == "1" {
		return
	}

	switch runtime.GOOS {
	case "windows":
		candidates := []string{
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
		}
		for _, bin := range candidates {
			if bin != "" {
				if _, err := os.Stat(bin); err == nil {
					_ = exec.Command(bin, "--app="+url, "--window-size=1280,820").Start()
					return
				}
			}
		}
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()

	case "darwin":
		_ = exec.Command("open", url).Start()

	default:
		for _, bin := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
			if path, err := exec.LookPath(bin); err == nil {
				_ = exec.Command(path, "--app="+url, "--window-size=1280,820").Start()
				return
			}
		}
		_ = exec.Command("xdg-open", url).Start()
	}
}
