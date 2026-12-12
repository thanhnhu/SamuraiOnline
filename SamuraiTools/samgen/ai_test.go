package main

import (
	"strings"
	"testing"
)

func TestWithAI(t *testing.T) {
	cmd := "[Command]\nname = \"x\"\n\n[Statedef -1]\n\n[State -1, a]\ntype = ChangeState\nvalue = 200\ntrigger1 = ctrl\ntrigger1 = command = \"x\"\n"
	got := withAI(cmd, "; AI\n\n")
	if !strings.Contains(got, "[Statedef -1]\n\n; AI\n\n[State -1, a]") {
		t.Errorf("AI block not first in state -1:\n%s", got)
	}
	if strings.Count(got, "trigger1 = !AILevel && ") != 2 {
		t.Errorf("human triggers not closed to the AI:\n%s", got)
	}
	if !strings.Contains(got, "name = \"x\"") {
		t.Errorf("commands changed:\n%s", got)
	}
}
