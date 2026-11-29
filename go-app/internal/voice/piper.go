package voice

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"deskpilot/internal/config"
)

const (
	piperWinZipURL = "https://github.com/rhasspy/piper/releases/download/2023.11.14-2/piper_windows_amd64.zip"
	defaultModel   = "en_US-lessac-medium.onnx"
	modelOnnxURL   = "https://huggingface.co/rhasspy/piper-voices/resolve/main/en/en_US/lessac/medium/en_US-lessac-medium.onnx"
	modelJSONURL   = "https://huggingface.co/rhasspy/piper-voices/resolve/main/en/en_US/lessac/medium/en_US-lessac-medium.onnx.json"
)

func piperInstallDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "DeskPilot", "piper")
}

// EnsurePiperInstalled checks for piper.exe and an .onnx voice model.
// If missing, it downloads and installs them into %LOCALAPPDATA%\DeskPilot\piper.
func EnsurePiperInstalled(cfg config.VoiceConfig) (string, string, error) {
	installDir := piperInstallDir()
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return "", "", err
	}

	// 1. Resolve piper.exe
	piperExe := ""
	if cfg.PiperPath != "" {
		if p, err := exec.LookPath(cfg.PiperPath); err == nil {
			piperExe = p
		}
	}
	managedExe := filepath.Join(installDir, "piper", "piper.exe")
	if piperExe == "" {
		if _, err := os.Stat(managedExe); err == nil {
			piperExe = managedExe
		}
	}
	if piperExe == "" {
		zipPath := filepath.Join(installDir, "piper_windows_amd64.zip")
		if err := downloadFile(piperWinZipURL, zipPath); err != nil {
			return "", "", fmt.Errorf("failed to download Piper: %w", err)
		}
		if err := unzip(zipPath, installDir); err != nil {
			return "", "", fmt.Errorf("failed to extract Piper: %w", err)
		}
		_ = os.Remove(zipPath)
		if _, err := os.Stat(managedExe); err != nil {
			return "", "", fmt.Errorf("piper.exe not found after extraction")
		}
		piperExe = managedExe
	}

	// 2. Resolve .onnx voice model
	modelPath := cfg.ModelPath
	if modelPath == "" {
		modelPath = filepath.Join(installDir, defaultModel)
	}
	if _, err := os.Stat(modelPath); err != nil {
		if err := downloadFile(modelOnnxURL, modelPath); err != nil {
			return "", "", fmt.Errorf("failed to download voice model: %w", err)
		}
		if err := downloadFile(modelJSONURL, modelPath+".json"); err != nil {
			return "", "", fmt.Errorf("failed to download voice model config: %w", err)
		}
	}

	return piperExe, modelPath, nil
}

// Speak synthesizes speech strictly using Piper (auto-installing Piper + voice model if missing).
func Speak(cfg config.VoiceConfig, text string) (string, error) {
	if !cfg.Enabled {
		return "", fmt.Errorf("voice briefing is disabled in config.yaml")
	}

	piperExe, modelPath, err := EnsurePiperInstalled(cfg)
	if err != nil {
		return "", err
	}

	wavPath := filepath.Join(os.TempDir(), "deskpilot_briefing.wav")
	cmd := exec.Command(piperExe, "--model", modelPath, "--output_file", wavPath)
	cmd.Stdin = bytes.NewBufferString(text)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("piper failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	playCmd := exec.Command("powershell", "-NoProfile", "-Command",
		fmt.Sprintf(`(New-Object Media.SoundPlayer '%s').PlaySync()`, wavPath))
	if err := playCmd.Run(); err != nil {
		return "", fmt.Errorf("audio playback failed: %w", err)
	}
	return "Piper", nil
}

func downloadFile(url, dest string) error {
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func unzip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()

	cleanDest := filepath.Clean(dest) + string(os.PathSeparator)
	for _, f := range r.File {
		target := filepath.Join(dest, f.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest) && filepath.Clean(target) != filepath.Clean(dest) {
			continue
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0o755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(target), 0o755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}
