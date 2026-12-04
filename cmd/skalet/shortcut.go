package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// This convenience opens the real browser. It carries the executable path only, never an owner credential.
func installBrowserShortcut(out io.Writer) error {
	if err := refusePrivileged(); err != nil {
		return err
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return writeBrowserShortcut(runtime.GOOS, program, homeDir, os.Getenv, out)
}

func writeBrowserShortcut(platform, program, homeDir string, env func(string) string, out io.Writer) error {
	if strings.ContainsAny(program, "\n\r\x00") {
		return errors.New("the executable path contains control characters")
	}
	write := func(path, body string, mode os.FileMode) error {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		f, err := os.CreateTemp(filepath.Dir(path), ".skalet-open-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(f.Name()) }()
		_, err = f.WriteString(body)
		if err == nil {
			err = f.Chmod(mode)
		}
		err = errors.Join(err, f.Close())
		if err != nil {
			return err
		}
		return os.Rename(f.Name(), path)
	}
	var shortcut string
	switch platform {
	case "darwin":
		shortcut = filepath.Join(homeDir, "Applications", "Open Skalet.app")
		contents := filepath.Join(shortcut, "Contents")
		if err := write(filepath.Join(contents, "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>app.skalet.open</string><key>CFBundleName</key><string>Open Skalet</string><key>CFBundleExecutable</key><string>open-skalet</string><key>CFBundlePackageType</key><string>APPL</string><key>LSUIElement</key><true/></dict></plist>`, 0600); err != nil {
			return err
		}
		quoted := "'" + strings.ReplaceAll(program, "'", "'\"'\"'") + "'"
		if err := write(filepath.Join(contents, "MacOS", "open-skalet"), "#!/bin/sh\nexec "+quoted+" open\n", 0700); err != nil {
			return err
		}
	case "linux":
		dir := env("XDG_DATA_HOME")
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(homeDir, ".local", "share")
		}
		shortcut = filepath.Join(dir, "applications", "app.skalet.open.desktop")
		quoted := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "$", "\\\\$", "\x60", "\\\\\x60", "%", "%%").Replace(program)
		if err := write(shortcut, "[Desktop Entry]\nType=Application\nName=Open Skalet\nTerminal=false\nExec=\""+quoted+"\" open\n", 0700); err != nil {
			return err
		}
	case "windows":
		start := env("APPDATA")
		if start == "" {
			return errors.New("the user's Start menu is unavailable")
		}
		shortcut = filepath.Join(start, "Microsoft", "Windows", "Start Menu", "Programs", "Open Skalet.lnk")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		script := `$ErrorActionPreference='Stop'; $shell=New-Object -ComObject WScript.Shell; $link=$shell.CreateShortcut($env:SKALET_SHORTCUT_FILE); $link.TargetPath=$env:SKALET_SHORTCUT_PROGRAM; $link.Arguments='open'; $link.WindowStyle=7; $link.Save()`
		shell := filepath.Join(env("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", script) // #nosec G204 -- Windows PowerShell, fixed script; paths are data
		cmd.Env = append(os.Environ(), "SKALET_SHORTCUT_FILE="+shortcut, "SKALET_SHORTCUT_PROGRAM="+program)
		if err := cmd.Run(); err != nil {
			return err
		}
	default:
		return errors.New("unsupported desktop platform")
	}
	_, err := fmt.Fprintln(out, shortcut)
	return err
}
