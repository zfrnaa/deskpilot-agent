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

// Speak synthesizes speech using Kokoro (Python one-shot) if available,
// falling back to Windows SAPI. Both exit immediately after playback finishes.
func Speak(cfg config.VoiceConfig, text string) (string, error) {
	if !cfg.Enabled {
		return "", fmt.Errorf("voice briefing is disabled in config.yaml")
	}

	if err := speakKokoro(text); err == nil {
		return "Kokoro", nil
	}

	if err := speakWindowsSAPI(text); err != nil {
		return "", fmt.Errorf("voice briefing failed: %w", err)
	}
	return "Windows SAPI", nil
}

func speakKokoro(text string) error {
	modelPath := "kokoro-v1.0.onnx"
	voicesPath := "voices-v1.0.bin"
	if home, err := os.UserHomeDir(); err == nil {
		cacheDir := filepath.Join(home, ".cache", "deskpilot", "kokoro")
		_ = os.MkdirAll(cacheDir, 0o755)
		modelPath = filepath.Join(cacheDir, "kokoro-v1.0.onnx")
		voicesPath = filepath.Join(cacheDir, "voices-v1.0.bin")

		if _, err := os.Stat(modelPath); err != nil {
			_ = downloadFile("https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0/kokoro-v1.0.onnx", modelPath)
		}
		if _, err := os.Stat(voicesPath); err != nil {
			_ = downloadFile("https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0/voices-v1.0.bin", voicesPath)
		}
	}

	py := fmt.Sprintf(`import sys, sounddevice as sd
from kokoro_onnx import Kokoro
k = Kokoro(%q, %q)
samples, sr = k.create(sys.stdin.read(), voice="af_heart", speed=1.0, lang="en-us")
sd.play(samples, sr)
sd.wait()`, modelPath, voicesPath)
	cmd := exec.Command("uv", "run", "python", "-c", py)
	cmd.Stdin = bytes.NewBufferString(text)
	return cmd.Run()
}

func speakWindowsSAPI(text string) error {
	ps := `Add-Type -AssemblyName System.Speech; $s = New-Object System.Speech.Synthesis.SpeechSynthesizer; $s.Speak([Console]::In.ReadToEnd())`
	cmd := exec.Command("powershell", "-NoProfile", "-Command", ps)
	cmd.Stdin = bytes.NewBufferString(text)
	return cmd.Run()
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

	absDest, err := filepath.Abs(dest)
	if err != nil {
		return err
	}

	for _, f := range r.File {
		entryName := filepath.Clean(f.Name)
		if filepath.IsAbs(entryName) {
			continue
		}
		if entryName == ".." || strings.HasPrefix(entryName, ".."+string(os.PathSeparator)) {
			continue
		}

		target := filepath.Join(absDest, entryName)
		absTarget, err := filepath.Abs(target)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(absTarget, absDest+string(os.PathSeparator)) && absTarget != absDest {
			continue
		}
		rel, err := filepath.Rel(absDest, absTarget)
		if err != nil {
			return err
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			continue
		}

		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(absTarget, 0o755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(absTarget), 0o755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(absTarget)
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
