// Package preview watches the panes a session opens in Nelson's world to show him
// something (SES-174): a test world's split from tmux-throwaway show or show-pane, or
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
//
// Everything here is a typed request to the world's sessions role (ATT-55): the caller
// owns the connection and passes it in.
package preview

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	at "forgejo.romaine.life/romaine-life/at-protocol/gen/go"
	"forgejo.romaine.life/romaine-life/at-protocol/gen/go/self"
)

// Sender is the name at-claude's wake gives these messages (at-claude wake -from).
const Sender = "tmux-preview"

// Role is the ordos role the pane-died hook starts: `<ordos.exe> tmux-preview died
// <pane>`, the same build as the world (ordos.md 2.1). HookArgv is that program up to
// the pane; tests point it at their own binary.
const Role = "tmux-preview"

// HookArgv is the argv the pane-died hook starts, before `died <pane>`; nil means this
// build's ordos.exe as the tmux-preview role (ordos.md 2.1).
var HookArgv []string

func hookArgv() ([]string, error) {
	if HookArgv != nil {
		return HookArgv, nil
	}
	return self.Role(Role)
}

// The pane options an armed pane carries, without their @.
const (
	optSession   = "preview-session"
	optLabel     = "preview-label"
	optThrowaway = "preview-throwaway"
)

// lastLines is how much of a dead pane's screen the wake carries.
const lastLines = 20

// SessionField is the Claude session running in a pane: claude-pane's hook marks the
// pane with it (@claude-session) when the session starts. A tool opening a preview asks
// the world for its caller pane's, which is the Watch's Session; it reads no environment
// (language-and-tools 3).
var SessionField = at.User("claude-session")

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

// ParsePane reads a pane as tmux names it (%5) or as a bare number.
func ParsePane(s string) (uint32, error) {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "%"), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%q is not a pane", s)
	}
	return uint32(n), nil
}

// Arm marks pane as w's preview and sets its pane-died hook, in one queue run of the
// world. dead says its program had already ended, in which case the caller reports it
// and closes the pane: a preview that never showed isn't a preview that closed.
func Arm(ctx context.Context, world *at.World, pane uint32, w Watch) (dead bool, err error) {
	argv, err := hookArgv()
	if err != nil {
		return false, err
	}
	argv = append(append([]string(nil), argv...), "died", "")
	set := func(name string, v *at.Value) *at.Request {
		return &at.Request{Request: &at.Request_SetOption{SetOption: &at.SetOption{
			Scope: at.OptionScope_OPTION_SCOPE_PANE, Target: at.PaneTarget(pane), Name: name, Value: v}}}
	}
	reqs := []*at.Request{
		set("remain-on-exit", at.TextValue("on")),
		set("@"+optSession, at.TextValue(w.Session)),
		set("@"+optLabel, at.TextValue(w.Label)),
	}
	if w.Throwaway != "" {
		reqs = append(reqs, set("@"+optThrowaway, at.TextValue(w.Throwaway)))
	}
	reqs = append(reqs,
		&at.Request{Request: &at.Request_SetHook{SetHook: &at.SetHook{
			Scope: at.HookScope_HOOK_SCOPE_PANE, Target: at.PaneTarget(pane), Hook: "pane-died",
			Actions: []*at.Request{{Request: &at.Request_StartProgram{StartProgram: &at.StartProgram{
				Program: &at.Program{Argv: argv, FromEvent: []*at.ArgFromEvent{
					{Index: uint32(len(argv) - 1), Field: at.Field_FIELD_PANE_ID}}}}}}},
		}}},
		&at.Request{Request: &at.Request_Query{Query: &at.Query{
			Target: at.PaneTarget(pane), Fields: []*at.FieldRef{at.Known(at.Field_FIELD_PANE_DEAD)}}}},
	)
	answers, err := world.Batch(ctx, &at.Batch{Requests: reqs})
	if err != nil {
		return false, err
	}
	all := answers.GetAnswers()
	for _, a := range all {
		if e := a.GetError(); e != nil {
			return false, &at.WorldError{Kind: e.GetKind(), Message: e.GetMessage()}
		}
	}
	if len(all) != len(reqs) {
		return false, fmt.Errorf("arming pane %%%d: the world answered %d of %d requests", pane, len(all), len(reqs))
	}
	return all[len(all)-1].GetRecord().Lookup(at.Known(at.Field_FIELD_PANE_DEAD)).GetFlag(), nil
}

// Disarm closes the panes showing throwaway without telling anyone: the session is
// ending that server itself.
func Disarm(ctx context.Context, world *at.World, throwaway string) error {
	recs, err := world.List(ctx, &at.List{Kind: at.ListKind_LIST_PANES, Scope: at.ListScope_LIST_SCOPE_ALL,
		Fields: []*at.FieldRef{at.Known(at.Field_FIELD_PANE_ID), at.User(optThrowaway)}})
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range recs.GetRecords() {
		pane := r.Lookup(at.Known(at.Field_FIELD_PANE_ID)).GetPane()
		if pane == nil || r.Lookup(at.User(optThrowaway)).GetText() != throwaway {
			continue
		}
		if err := world.Kill(ctx, &at.Kill{Kind: at.KillKind_KILL_PANE, Target: at.PaneTarget(pane.GetId())}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Death is what the hook found of a pane whose program ended.
type Death struct {
	Pane, Window string
	Watch
	// Status is the program's exit status; Signal names the signal instead when one
	// ended it.
	Status int64
	Signal string
	// Lines are the last lines its screen showed.
	Lines []string
}

// Clean says the program ended with status 0, as when he quits it: nothing to tell.
func (d Death) Clean() bool { return d.Status == 0 && d.Signal == "" }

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
	program := "exited with status " + strconv.FormatInt(d.Status, 10)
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
func Died(ctx context.Context, world *at.World, pane uint32, wake func(session, text string) error) (d Death, ok bool, err error) {
	fields := []*at.FieldRef{
		at.Known(at.Field_FIELD_PANE_DEAD), at.Known(at.Field_FIELD_PANE_DEAD_STATUS), at.Known(at.Field_FIELD_PANE_DEAD_SIGNAL),
		at.User(optLabel), at.User(optSession), at.User(optThrowaway),
		at.Known(at.Field_FIELD_SESSION_NAME), at.Known(at.Field_FIELD_WINDOW_INDEX), at.Known(at.Field_FIELD_WINDOW_NAME),
	}
	r, err := world.Query(ctx, &at.Query{Target: at.PaneTarget(pane), Fields: fields})
	if err != nil {
		return d, false, err
	}
	label := r.Lookup(at.User(optLabel)).GetText()
	if !r.Lookup(at.Known(at.Field_FIELD_PANE_DEAD)).GetFlag() || label == "" {
		return d, false, nil
	}
	d = Death{
		Pane: fmt.Sprintf("%%%d", pane),
		Window: fmt.Sprintf("%s:%d (%s)", r.Lookup(at.Known(at.Field_FIELD_SESSION_NAME)).GetText(),
			r.Lookup(at.Known(at.Field_FIELD_WINDOW_INDEX)).GetNumber(), r.Lookup(at.Known(at.Field_FIELD_WINDOW_NAME)).GetText()),
		Status: r.Lookup(at.Known(at.Field_FIELD_PANE_DEAD_STATUS)).GetNumber(),
		Signal: r.Lookup(at.Known(at.Field_FIELD_PANE_DEAD_SIGNAL)).GetText(),
		Watch:  Watch{Label: label, Session: r.Lookup(at.User(optSession)).GetText(), Throwaway: r.Lookup(at.User(optThrowaway)).GetText()},
	}
	start := int32(-200)
	if c, err := world.Capture(ctx, &at.Capture{Target: at.PaneTarget(pane), StartLine: &start, Join: true}); err == nil {
		lines := make([]string, 0, len(c.GetLines()))
		for _, l := range c.GetLines() {
			lines = append(lines, l.GetText())
		}
		d.Lines = tail(lines)
	}
	killErr := world.Kill(ctx, &at.Kill{Kind: at.KillKind_KILL_PANE, Target: at.PaneTarget(pane)})
	if d.Clean() || d.Session == "" {
		return d, true, killErr
	}
	return d, true, errors.Join(killErr, wake(d.Session, d.Message()))
}

// tail is a screen's last lines, without the blank rows below them or the line tmux
// adds to a dead pane.
func tail(screen []string) []string {
	lines := append([]string(nil), screen...)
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
