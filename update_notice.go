package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/portapps/portapps/v3/pkg/log"
	"github.com/portapps/portapps/v3/pkg/win"
	"github.com/portapps/waterfox-portable/internal/selfupdate"
	"github.com/portapps/waterfox-portable/internal/version"
)

// The launcher version comes from the executable itself. portapp.json stays
// behind when a user replaces only the executable.
//
//go:embed build.properties
var buildProperties string

// The release workflow signs every launcher with the matching private key.
//
//go:embed launcher-signing-key.pub
var signingKey []byte

const launcherDownload = "https://github.com/HyperCriSiS/waterfox-portable/releases/download/%s/waterfox-portable-win64.exe"

func ask(text string) bool {
	answer, err := win.MsgBox(fmt.Sprintf("%s portable", app.Name), text,
		win.MsgBoxBtnYesNo|win.MsgBoxIconInformation|win.MsgBoxTopMost)
	if err != nil {
		log.Error().Err(err).Msg("Cannot create dialog box")
		return false
	}
	return answer == win.MsgBoxSelectYes
}

// selfUpdateEnabled reads the user's choice and asks for it on the first
// start. The file is created with "off" before the question appears and only
// its creator asks, so the question can never come twice.
func selfUpdateEnabled() bool {
	if runtime.GOARCH != "amd64" {
		return false
	}
	choiceFile := filepath.Join(app.DataPath, "launcher-selfupdate.txt")
	file, err := os.OpenFile(choiceFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		choice, _ := os.ReadFile(choiceFile)
		return strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(string(choice), "\ufeff")), "on")
	}
	_, err = file.WriteString("off")
	if file.Close() != nil || err != nil {
		return false
	}
	return ask("The portable launcher can update itself. When a new launcher is released, it asks first, then downloads the signed file from GitHub and replaces the launcher executable. Waterfox itself updates on its own either way.\n\nEnable launcher self-update?\n\nTo change this later, write on or off into data\\launcher-selfupdate.txt.") &&
		os.WriteFile(choiceFile, []byte("on"), 0644) == nil
}

func download(client *http.Client, address string, limit int64) ([]byte, error) {
	resp, err := client.Get(address)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", address, resp.Status)
	}
	content, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(content)) > limit {
		err = fmt.Errorf("%s: larger than %d bytes", address, limit)
	}
	return content, err
}

// updateLauncher replaces the running executable with the launcher of the
// release tag. Nothing is replaced unless its signature matches.
func updateLauncher(tag string) error {
	client := &http.Client{Timeout: time.Minute}
	address := fmt.Sprintf(launcherDownload, url.PathEscape(tag))
	exe, err := download(client, address, 64<<20)
	if err != nil {
		return err
	}
	signature, err := download(client, address+".sig", 1024)
	if err != nil {
		return err
	}
	if err := selfupdate.Verify(signingKey, tag, exe, string(signature)); err != nil {
		return err
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	return selfupdate.Replace(path, exe)
}

// notifyLauncherUpdate tells the user once per version when a release with a
// newer launcher exists. It returns the page to open, if any, or restart when
// the launcher replaced itself and the new one has to be started instead.
// Waterfox updates itself, so a release that only raises app.release is
// ignored. Starts with arguments (links, headless, screenshots) are never
// interrupted, and GitHub is asked at most once a day.
func notifyLauncherUpdate() (page []string, restart bool) {
	if len(os.Args) > 1 || os.Getenv("MOZ_HEADLESS") != "" {
		return nil, false
	}
	selfUpdate := selfUpdateEnabled()
	seenFile := filepath.Join(app.DataPath, "launcher-update-seen.txt")
	if info, err := os.Stat(seenFile); err == nil && time.Since(info.ModTime()) < 24*time.Hour {
		return nil, false
	}
	seen, _ := os.ReadFile(seenFile)
	if err := os.WriteFile(seenFile, seen, 0644); err != nil {
		log.Error().Err(err).Msg("Cannot remember launcher update check")
		return nil, false
	}

	client := http.Client{Timeout: 2 * time.Second}
	// Not app.Info.URL: portapp.json can come from another package.
	resp, err := client.Get("https://api.github.com/repos/HyperCriSiS/waterfox-portable/releases/latest")
	if err != nil {
		log.Debug().Err(err).Msg("Cannot check for launcher updates")
		return nil, false
	}
	defer resp.Body.Close()
	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&release) != nil {
		return nil, false
	}

	latest, _, _ := strings.Cut(release.TagName, "-")
	current := version.FromProperties(buildProperties)
	if current == "" || !version.Newer(latest, current) || strings.TrimSpace(string(seen)) == latest {
		return nil, false
	}
	if err := os.WriteFile(seenFile, []byte(latest), 0644); err != nil {
		log.Error().Err(err).Msg("Cannot remember launcher update notice")
		return nil, false
	}

	available := fmt.Sprintf("A new portable launcher is available (%s, you have %s). Waterfox itself keeps updating on its own; this update is for the portable launcher.\n\n", latest, current)
	question := available + "Replace only the launcher executable. Keep your app and data folders.\n\nOpen the release page?"
	if selfUpdate {
		if !ask(available + "Download and install it now?") {
			return nil, false
		}
		err := updateLauncher(release.TagName)
		if err == nil {
			return nil, true
		}
		log.Error().Err(err).Msg("Cannot update the launcher")
		// Offer this version again at the next daily check.
		os.WriteFile(seenFile, seen, 0644)
		question = "The launcher could not update itself. Replace the launcher executable by hand and keep your app and data folders.\n\nOpen the release page?"
	}
	if ask(question) && strings.HasPrefix(release.HTMLURL, "https://github.com/") {
		return []string{release.HTMLURL}, false
	}
	return nil, false
}
