package preview

import (
	"strings"
	"testing"
)

// A preview's wake is the system's report (AGT-45): a heading, a table of facts with
// its label kept from reading as markdown, and its last lines in a block no line of
// theirs can close.
func TestTheWakeIsAHeadingATableAndTheLastLines(t *testing.T) {
	d := Death{Pane: "%5", Window: "@2", Watch: Watch{Label: "strip | *new*", Throwaway: "t1"}, Signal: "9",
		Lines: []string{"panic: ```", "exit"}}
	want := "**Preview closed**\n\n| | |\n|---|---|\n" +
		`| preview | strip \| \*new\* |` + "\n" +
		"| program | ended by signal 9 |\n" +
		"| closed by | its program, not Nelson |\n" +
		"\n<!-- for-claude -->\n\n| | |\n|---|---|\n" +
		"| pane | %5, in window @2, now gone |\n" +
		"| test server | t1: an attach exits 1 when its server ends, by its time limit, kill-server or a crash |\n" +
		"\n**Last lines**\n\n````\npanic: ```\nexit\n````"
	if got := d.Message(); got != want {
		t.Fatalf("got\n%s\n\nwant\n%s", got, want)
	}

	d = Death{Pane: "%5", Window: "@2", Watch: Watch{Label: "quiet"}, Status: 1}
	want = "**Preview closed**\n\n| | |\n|---|---|\n| preview | quiet |\n" +
		"| program | exited with status 1 |\n| closed by | its program, not Nelson |\n" +
		"\n<!-- for-claude -->\n\n| | |\n|---|---|\n| pane | %5, in window @2, now gone |\n| screen | empty |"
	if got := d.Message(); got != want {
		t.Fatalf("an empty screen: got\n%s\n\nwant\n%s", got, want)
	}
}

// What at-claude's window draws, the part before the for-claude line, is what Nelson
// needs (ATC-178): which preview, how its program ended, who closed it. The pane, the
// test server and the screen are Claude's, after it.
func TestNelsonsRowsComeBeforeTheForClaudeLine(t *testing.T) {
	d := Death{Pane: "%5", Window: "@2", Watch: Watch{Label: "strip", Throwaway: "t1"}, Status: 1,
		Lines: []string{"the last words"}}
	his, claudes, ok := strings.Cut(d.Message(), "\n"+ForClaude+"\n")
	if !ok {
		t.Fatalf("no %s line:\n%s", ForClaude, d.Message())
	}
	for _, want := range []string{"| preview | strip |", "| program | exited with status 1 |", "| closed by |"} {
		if !strings.Contains(his, want) {
			t.Errorf("Nelson's part doesn't say %q:\n%s", want, his)
		}
	}
	for _, want := range []string{"| pane |", "| test server |", "**Last lines**", "the last words"} {
		if strings.Contains(his, want) {
			t.Errorf("Nelson's part says %q, which is Claude's:\n%s", want, his)
		}
		if !strings.Contains(claudes, want) {
			t.Errorf("Claude's part doesn't say %q:\n%s", want, claudes)
		}
	}
}

// The hook names its pane as the world formats a pane id (%5); people and older
// callers pass the same, and a bare number is the id itself.
func TestAPaneIsReadAsTmuxNamesItOrAsItsNumber(t *testing.T) {
	for in, want := range map[string]uint32{"%5": 5, "12": 12} {
		if got, err := ParsePane(in); err != nil || got != want {
			t.Errorf("ParsePane(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "%", "@3", "%x"} {
		if _, err := ParsePane(in); err == nil {
			t.Errorf("ParsePane(%q) took it as a pane", in)
		}
	}
}
