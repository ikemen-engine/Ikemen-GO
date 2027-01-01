// Command launcher serves the browser build from its own folder and opens it in
// the default browser, so players can start it with a double-click. Browsers
// refuse to load the game from file:// URLs.
package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// Saves live in browser storage, which is tied to the address including the port.
// A fixed port keeps them across launches.
const basePort = 8780

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		// Keep the window open long enough to read the error.
		fmt.Println("Press Enter to close this window.")
		fmt.Scanln()
		os.Exit(1)
	}
}

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(dir, "ikemen.wasm")); err != nil {
		return fmt.Errorf("ikemen.wasm not found next to the launcher in %s", dir)
	}
	version, _ := os.ReadFile(filepath.Join(dir, "version.txt"))

	for port := basePort; port < basePort+10; port++ {
		url := "http://127.0.0.1:" + strconv.Itoa(port) + "/"
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			// The game may already be running from an earlier launch.
			if len(version) > 0 && serves(url, version) {
				fmt.Println("Ikemen GO is already running at", url)
				openBrowser(url)
				return nil
			}
			continue
		}
		if port != basePort {
			fmt.Printf("Port %d is busy. Saves made on this port are separate from the usual ones.\n", basePort)
		}
		fmt.Println("Ikemen GO is running at", url)
		fmt.Println("Keep this window open while playing. Close it to stop the game.")
		openBrowser(url)
		return http.Serve(ln, handler(dir))
	}
	return fmt.Errorf("ports %d to %d are all in use", basePort, basePort+9)
}

func handler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Same as serve.py: let the in-game update check see new files.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}

// serves reports whether url already serves this build.
func serves(url string, version []byte) bool {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url + "version.txt")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	return err == nil && resp.StatusCode == http.StatusOK && bytes.Equal(body, version)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		fmt.Println("Open", url, "in your browser.")
	}
}
