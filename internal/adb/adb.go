// Package adb is a small, dependency-free wrapper around the Android Debug
// Bridge command-line tool. All device access in Firebreak goes through it.
package adb

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Device addresses one adb target. An empty Serial lets adb choose
// (ANDROID_SERIAL or the only attached device).
type Device struct {
	Serial string
}

// Entry is one line from `adb devices -l`.
type Entry struct {
	Serial string
	State  string
	Fields map[string]string
}

// Error carries the command that failed together with its stderr.
type Error struct {
	Args   []string
	Output string
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = strings.TrimSpace(e.Output)
	}
	if msg == "" {
		return fmt.Sprintf("adb %s: %v", strings.Join(e.Args, " "), e.Err)
	}
	return fmt.Sprintf("adb %s: %v: %s", strings.Join(e.Args, " "), e.Err, msg)
}

func (e *Error) Unwrap() error { return e.Err }

func (d *Device) base(args ...string) []string {
	if d.Serial == "" {
		return args
	}
	return append([]string{"-s", d.Serial}, args...)
}

// Available reports whether an `adb` binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("adb")
	return err == nil
}

// Version returns the adb version banner's first line.
func Version(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "adb", "version").Output()
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line), nil
}

// clean normalises adb's CRLF shell output.
func clean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimRight(s, " \t\r\n")
}

// Run executes adb with args and returns cleaned stdout.
func (d *Device) Run(ctx context.Context, args ...string) (string, error) {
	full := d.base(args...)
	cmd := exec.CommandContext(ctx, "adb", full...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return clean(out.String()), &Error{Args: full, Output: out.String(), Stderr: errb.String(), Err: err}
	}
	return clean(out.String()), nil
}

// Shell runs a command through `adb shell` on the device.
func (d *Device) Shell(ctx context.Context, script string) (string, error) {
	return d.Run(ctx, "shell", script)
}

// Stream runs adb with args, wiring stdout/stderr straight to the terminal.
func (d *Device) Stream(ctx context.Context, args ...string) error {
	full := d.base(args...)
	cmd := exec.CommandContext(ctx, "adb", full...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return &Error{Args: full, Err: err}
	}
	return nil
}

// Push copies a local file to an absolute device path.
func (d *Device) Push(ctx context.Context, local, remote string) error {
	_, err := d.Run(ctx, "push", local, remote)
	return err
}

// Pull copies a device file to a local path.
func (d *Device) Pull(ctx context.Context, remote, local string) error {
	_, err := d.Run(ctx, "pull", remote, local)
	return err
}

// List parses `adb devices -l`.
func List(ctx context.Context) ([]Entry, error) {
	out, err := exec.CommandContext(ctx, "adb", "devices", "-l").Output()
	if err != nil {
		return nil, fmt.Errorf("adb devices: %w", err)
	}
	var entries []Entry
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		e := Entry{Serial: fields[0], State: fields[1], Fields: map[string]string{}}
		for _, f := range fields[2:] {
			if k, v, ok := strings.Cut(f, ":"); ok {
				e.Fields[k] = v
			}
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// Connect runs `adb connect host:port`.
func Connect(ctx context.Context, addr string) (string, error) {
	out, err := exec.CommandContext(ctx, "adb", "connect", addr).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// WaitForDevice blocks until the target is online (or ctx ends).
func (d *Device) WaitForDevice(ctx context.Context) error {
	_, err := d.Run(ctx, "wait-for-device")
	return err
}

// Reboot reboots the target and waits for it to come back (best effort).
func (d *Device) Reboot(ctx context.Context) error {
	if _, err := d.Run(ctx, "reboot"); err != nil {
		return err
	}
	return d.WaitForDevice(ctx)
}

// Quote wraps a string in POSIX single quotes, safe for `su -c`.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
