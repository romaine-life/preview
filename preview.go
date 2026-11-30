// Package preview watches the panes a session opens in Nelson's tmux window to show him
// something (SES-174): a test server's split from tmux-throwaway show or show-pane, or
// a window from tmux-preview window. When one closes some way other than by him, the
// session is told, through at-claude's wake as tmux-preview's message, with the pane's
// last lines; when he closes it, nothing is said.
//
// The two are told apart by how the pane ends, with no guessing. His Ctrl+W (the at
// config's binding) and an agent's own close run kill-pane, which fires no hook. A
// program that ends, crashes or is killed leaves its pane dead, since an armed pane
// keeps remain-on-exit on, and fires pane-died, whose hook runs `tmux-preview died`.
// That reads the exit status: 0 is the program ending as asked, so the pane just
// closes; anything else (an error, a force close, the attach of a test server that
// ended) wakes the session. Either way the dead pane is removed, so none is left
// holding his rows (HOMECFG-219).
package preview

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Sender is the name at-claude's wake gives these messages (at-claude wake -from).
const Sender = "tmux-preview"

// HookProgram is what the pane-died hook runs, found on the tmux server's PATH, as
// the at config runs strip-owner.exe. Tests point it at their own binary.
var HookProgram = "tmux-preview.exe"

// The pane options an armed pane carries.
const (
	optSession   = "@preview-session"
	optLabel     = "@preview-label"
	optThrowaway = "@preview-throwaway"
)

// lastLines is how much of a dead pane's screen the wake carries.
const lastLines = 20

// Watch is what an armed pane is.
type Watch struct {
	// Session is the Claude session that opened it, which is woken; empty for one
	// opened outside at-claude, which is cleaned up but tells no one.
	Session string
	// Label names the preview in the wake, as the session opened it.
	Label string
	// Throwaway is the test server it shows, if any, so tmux-throwaway end can close it
	// first and the session isn't told of its own close.
	Throwaway string
}

// Tmux runs a call on the caller's server: the tmux on PATH, through its TMUX.
func Tmux(args ...string) (string, error) {
	out, err := exec.Command("tmux", args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("tmux %s: %w: %s", args[0], err, text)
	}
	return text, nil
}

// Arm marks pane as w's preview and sets its pane-died hook. dead says its program had
// already ended, in which case the caller reports it and closes the pane: a preview
// that never showed isn't a preview that closed.
func Arm(pane string, w Watch) (dead bool, err error) {
	hook := fmt.Sprintf(`run-shell -b "%s died #{hook_pane}"`, strings.ReplaceAll(HookProgram, `\`, `/`))
	args := []string{
		"set-option", "-p", "-t", pane, "remain-on-exit", "on", ";",
		"set-option", "-p", "-t", pane, optSession, w.Session, ";",
		"set-option", "-p", "-t", pane, optLabel, w.Label, ";",
	}
	if w.Throwaway != "" {
		args = append(args, "set-option", "-p", "-t", pane, optThrowaway, w.Throwaway, ";")
	}
	args = append(args, "set-hook", "-p", "-t", pane, "pane-died", hook, ";",
		"display-message", "-p", "-t", pane, "#{pane_dead}")
	out, err := Tmux(args...)
	if err != nil {
		return false, err
	}
	return out == "1", nil
}

// Disarm closes the panes showing throwaway without telling anyone: the session is
// ending that server itself.
func Disarm(throwaway string) error {
	out, err := Tmux("list-panes", "-a", "-F", "#{pane_id}\t#{"+optThrowaway+"}")
	if err != nil {
		return err
	}
	var errs []error
	for _, line := range strings.Split(out, "\n") {
		pane, name, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if name == throwaway && pane != "" {
			if _, err := Tmux("kill-pane", "-t", pane); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Death is what the hook found of a pane whose program ended.
type Death struct {
	Pane, Window string
	Watch
	// Status is the program's exit status, as tmux has it; Signal is set instead when
	// a signal ended it.
	Status, Signal string
	// Lines are the last lines its screen showed.
	Lines []string
}

// Clean says the program ended with status 0, as when he quits it: nothing to tell.
func (d Death) Clean() bool { return d.Status == "0" && d.Signal == "" }

// ForClaude is the line at-claude's window draws a message only down to: what follows
// it is for the session, and Nelson opens the whole message with a click.
const ForClaude = "<!-- for-claude -->"

// Message is the session's wake, which Nelson reads in the at-claude window as the
// system's report, as strip-owner's notices are (AGT-45): a bold heading naming what
// happened, a table of facts with no prose or instruction, then the screen's last lines.
//
// The window shows Nelson what happened: which preview, how its program ended, who
// closed it. Claude's diagnostics (the pane, the test server, the screen) go after a
// ForClaude line in a table of their own, behind it (ATC-178). The pane and the screen
// are always known, so the line is always there.
func (d Death) Message() string {
	program := "exited with status " + d.Status
	if d.Signal != "" {
		program = "ended by signal " + d.Signal
	}
	var b strings.Builder
	table := func() { b.WriteString("| | |\n|---|---|\n") }
	row := func(key, value string) {
		b.WriteString("| " + key + " | " + cell.Replace(value) + " |\n")
	}
	b.WriteString("**Preview closed**\n\n")
	table()
	row("preview", d.Label)
	row("program", program)
	row("closed by", "its program, not Nelson")
	b.WriteString("\n" + ForClaude + "\n\n")
	table()
	row("pane", d.Pane+", in window "+d.Window+", now gone")
	if d.Throwaway != "" {
		row("test server", d.Throwaway+": an attach exits 1 when its server ends, by its time limit, kill-server or a crash")
	}
	if len(d.Lines) == 0 {
		row("screen", "empty")
		return strings.TrimRight(b.String(), "\n")
	}
	fence := "```"
	for strings.Contains(strings.Join(d.Lines, "\n"), fence) {
		fence += "`"
	}
	b.WriteString("\n**Last lines**\n\n" + fence + "\n" + strings.Join(d.Lines, "\n") + "\n" + fence)
	return b.String()
}

// cell escapes what would end a table cell early or read as markdown in it.
var cell = strings.NewReplacer("\r", "", "\n", " ", "|", `\|`, `\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`)

// Died is the pane-died hook: it reads pane, removes it, and wakes the session that
// opened it unless it ended cleanly. ok is false for a pane this package never armed
// or one that isn't dead, which it leaves alone.
func Died(pane string, wake func(session, text string) error) (d Death, ok bool, err error) {
	const sep = "\x1f"
	out, err := Tmux("display-message", "-p", "-t", pane, strings.Join([]string{
		"#{pane_dead}", "#{pane_dead_status}", "#{pane_dead_signal}", "#{" + optLabel + "}",
		"#{" + optSession + "}", "#{" + optThrowaway + "}", "#{session_name}:#{window_index} (#{window_name})",
	}, sep))
	if err != nil {
		return d, false, err
	}
	f := strings.Split(out, sep)
	if len(f) != 7 || f[0] != "1" || f[3] == "" {
		return d, false, nil
	}
	d = Death{Pane: pane, Window: f[6], Status: f[1], Signal: f[2], Watch: Watch{Label: f[3], Session: f[4], Throwaway: f[5]}}
	if screen, err := Tmux("capture-pane", "-p", "-J", "-t", pane, "-S", "-200"); err == nil {
		d.Lines = tail(screen)
	}
	_, killErr := Tmux("kill-pane", "-t", pane)
	if d.Clean() || d.Session == "" {
		return d, true, killErr
	}
	return d, true, errors.Join(killErr, wake(d.Session, d.Message()))
}

// tail is a screen's last lines, without the blank rows below them or the line tmux
// adds to a dead pane.
func tail(screen string) []string {
	lines := strings.Split(strings.ReplaceAll(screen, "\r\n", "\n"), "\n")
	for len(lines) > 0 {
		last := strings.TrimSpace(lines[len(lines)-1])
		if last != "" && !strings.HasPrefix(last, "Pane is dead") {
			break
		}
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	if len(lines) > lastLines {
		lines = lines[len(lines)-lastLines:]
	}
	return lines
}
