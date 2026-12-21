//go:build windows

package main

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
)

func pickFolderOS(ctx context.Context) (string, error) {
	// Uses the modern Windows 11 Explorer dialog (with Quick Access, OneDrive,
	// Desktop & address bar) instead of the legacy XP tree, brought to front.
	ps := `Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Title = 'Select a project folder for Crypton'
$d.ValidateNames = $false
$d.CheckFileExists = $false
$d.CheckPathExists = $true
$d.FileName = 'Select Folder'
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$owner.StartPosition = 'CenterScreen'
$owner.Opacity = 0
$owner.ShowInTaskbar = $false
$owner.Show()
$owner.Activate()
$res = $d.ShowDialog($owner)
$owner.Close()
if ($res -eq [System.Windows.Forms.DialogResult]::OK) {
  Write-Output ([System.IO.Path]::GetDirectoryName($d.FileName))
}`
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func pickGGUFFileOS(ctx context.Context) (string, error) {
	ps := `Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Title = 'Select a local .gguf model file for Crypton'
$d.Filter = 'GGUF Models (*.gguf)|*.gguf|All Files (*.*)|*.*'
$d.CheckFileExists = $true
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$owner.StartPosition = 'CenterScreen'
$owner.Opacity = 0
$owner.ShowInTaskbar = $false
$owner.Show()
$owner.Activate()
$res = $d.ShowDialog($owner)
$owner.Close()
if ($res -eq [System.Windows.Forms.DialogResult]::OK) {
  Write-Output $d.FileName
}`
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
