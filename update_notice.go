package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/portapps/portapps/v3/pkg/log"
	"github.com/portapps/portapps/v3/pkg/mutex"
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

const launcherDownload = "https://github.com/HyperCriSiS/waterfox-portable/releases/download/%s/waterfox-portable.exe"

// ask returns the pressed button. Cancel, also by closing the dialog, leaves
// the question open: the next start asks again.
func ask(text string) int {
	answer, err := win.MsgBox(fmt.Sprintf("%s portable", app.Name), text+"\n\nCancel asks again at the next start.",
		win.MsgBoxBtnYesNoCancel|win.MsgBoxIconInformation|win.MsgBoxTopMost)
	if err != nil {
		log.Error().Err(err).Msg("Cannot create dialog box")
		return win.MsgBoxSelectCancel
	}
	return answer
}

// selfUpdateChoice reads the user's choice from the launcher configuration.
func selfUpdateChoice(configFile string) *bool {
	config, _ := os.ReadFile(configFile)
	return selfupdate.Choice(config)
}

// selfUpdateEnabled reads the user's choice and asks for it on the first
// start. Several launchers can start at once: only one of them asks.
func selfUpdateEnabled() bool {
	if runtime.GOARCH != "amd64" {
		return false
	}
	configFile := filepath.Join(app.RootPath, app.ID+".yml")
	if choice := selfUpdateChoice(configFile); choice != nil {
		return *choice
	}
	mu, err := mutex.Create(app.ID + "-self-update")
	if err != nil {
		return false
	}
	defer mutex.Release(mu)
	if choice := selfUpdateChoice(configFile); choice != nil {
		return *choice
	}
	// Ask only when the answer can be kept.
	config, err := os.ReadFile(configFile)
	if err == nil {
		var file *os.File
		if file, err = os.OpenFile(configFile, os.O_WRONLY, 0); err == nil {
			file.Close()
			_, err = selfupdate.SetChoice(config, false)
		}
	}
	if err != nil && !os.IsNotExist(err) {
		log.Error().Err(err).Msg("Cannot keep the self-update choice")
		return false
	}
	answer := ask(fmt.Sprintf("The portable launcher can update itself. When a new launcher is released, it asks first, then downloads the signed file from GitHub and replaces the launcher executable. Waterfox itself updates on its own either way.\n\nEnable launcher self-update?\n\nTo change this later, set self_update to true or false in %s.yml.", app.ID))
	if answer == win.MsgBoxSelectCancel {
		return false
	}
	enabled := answer == win.MsgBoxSelectYes
	// Written beside the file and moved into place, so a crash cannot leave
	// half a configuration.
	if config, err = selfupdate.SetChoice(config, enabled); err == nil {
		if err = os.WriteFile(configFile+".new", config, 0644); err == nil {
			err = os.Rename(configFile+".new", configFile)
		}
	}
	if err != nil {
		log.Error().Err(err).Msg("Cannot keep the self-update choice")
		return false
	}
	return enabled
}

// updateLauncher replaces the running executable with the launcher of the
// release tag. Nothing is replaced unless its signature matches.
func updateLauncher(tag string) error {
	// The progress window belongs to the thread that created it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window := showProgress(fmt.Sprintf("%s portable", app.Name), "Downloading the new launcher")
	address := fmt.Sprintf(launcherDownload, url.PathEscape(tag))
	exe, err := selfupdate.Download(address, 64<<20, window.update)
	var signature []byte
	if err == nil {
		signature, err = selfupdate.Download(address+".sig", 1024, func(int64, int64) bool { return !window.canceled() })
	}
	// The last moment to cancel: after it the window is gone.
	if err == nil && window.canceled() {
		err = selfupdate.ErrCanceled
	}
	window.close()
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
	// Whatever package was installed, only the launcher executable is replaced.
	// It may have been renamed.
	name := "waterfox-portable.exe"
	if exe, err := os.Executable(); err == nil {
		name = filepath.Base(exe)
	}
	manual := "download waterfox-portable.exe from the release page, close Waterfox and replace the launcher with it. Keep your app and data folders."
	if !strings.EqualFold(name, "waterfox-portable.exe") {
		manual = fmt.Sprintf("download waterfox-portable.exe from the release page, close Waterfox, rename the file to %s and replace the launcher with it. Keep your app and data folders.", name)
	}
	question := available + "To update, " + manual + "\n\nOpen the release page?\n\nNo skips this version."
	// On Cancel today's check is forgotten, so the next start asks again.
	decide := func(text string) bool {
		answer := ask(text)
		if answer == win.MsgBoxSelectCancel {
			os.Remove(seenFile)
		}
		return answer == win.MsgBoxSelectYes
	}
	if selfUpdate {
		if !decide(available + "Download and install it now?\n\nNo skips this version.") {
			return nil, false
		}
		err := updateLauncher(release.TagName)
		if err == nil {
			return nil, true
		}
		log.Error().Err(err).Msg("Cannot update the launcher")
		if errors.Is(err, selfupdate.ErrCanceled) {
			os.Remove(seenFile)
			return nil, false
		}
		// Offer this version again at the next daily check.
		os.WriteFile(seenFile, seen, 0644)
		question = "The launcher could not update itself. To update by hand, " + manual + "\n\nOpen the release page?\n\nNo asks again tomorrow."
	}
	if decide(question) && strings.HasPrefix(release.HTMLURL, "https://github.com/") {
		return []string{release.HTMLURL}, false
	}
	return nil, false
}
