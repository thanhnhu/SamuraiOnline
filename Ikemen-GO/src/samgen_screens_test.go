package main

import (
	"os"
	"path/filepath"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// The select cursor, in the module samgen installs: rows stay rows. Even
// places of the line-up are the back row, odd ones the front row.
func TestSamgenSelectCursor(t *testing.T) {
	dir := filepath.Join("..", "data", "samsho2")
	for _, f := range []string{"ss2screens.lua", "ss2data.lua"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Skip("samgen's motif is not generated")
		}
	}
	l := lua.NewState()
	defer l.Close()
	// Just enough of the engine for the module to load and the cursor to move.
	if err := l.DoString(`
		pressed, moved = nil, 0
		local nothing = function() return nil end
		setmetatable(_G, {__index = function() return nothing end})
		hook = {add = nothing}
		motif = {Snd = 1, select_info = {rows = 1, columns = 15, cell = {}}}
		for _, k in ipairs({"up", "down", "left", "right"}) do motif.select_info.cell[k] = {key = k} end
		start = {f_cellMovement = nothing, f_selectVersus = nothing, t_grid = {{}}}
		for i = 1, 15 do start.t_grid[1][i] = {char = "c" .. i} end
		getInput = function(_, key) return key == pressed end
		sndPlay = function() moved = moved + 1 end
		package.preload["data.samsho2.ss2data"] = function() return dofile("../data/samsho2/ss2data.lua") end
		dofile("../data/samsho2/ss2screens.lua")
		function walk(key, from, n)
			pressed = key
			local out = ""
			for _ = 1, n do from = start.f_cellMovement(from, 0, 1, 1, {1, 1}) out = out .. from .. " " end
			return out
		end`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		key     string
		from, n int
		want    string
	}{
		{"right", 0, 8, "2 4 6 8 10 12 14 1 "}, // along the back row, then the front one
		{"right", 1, 3, "3 5 7 "},
		{"left", 4, 3, "2 0 13 "},
		{"down", 4, 1, "5 "},
		{"up", 5, 1, "4 "},
		{"up", 0, 1, "14 "},
	} {
		if err := l.CallByParam(lua.P{Fn: l.GetGlobal("walk"), NRet: 1, Protect: true}, lua.LString(c.key), lua.LNumber(c.from), lua.LNumber(c.n)); err != nil {
			t.Fatal(err)
		}
		if got := l.ToString(-1); got != c.want {
			t.Errorf("%s from %d goes %q, want %q", c.key, c.from, got, c.want)
		}
		l.Pop(1)
	}
	if n := l.GetGlobal("moved"); n != lua.LNumber(17) {
		t.Errorf("%v move sounds, want 17", n)
	}
}
