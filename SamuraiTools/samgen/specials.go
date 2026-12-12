package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Extra special moves. samgen reads each character's own specials from the
// game (commands.go); a moves file can add more, one per line:
//
//	# ply  slot  stance  command          name
//	00     316   S       ~D,DF,F,x        whirlwind slash
//
// ply is the character number (hex, as in PLY_xx), slot the game animation,
// stance S/C/A, and command uses .cmd syntax. Frame data, boxes, movement and
// damage still come from the script.

type Special struct {
	Ply     int
	Slot    int
	Stance  string
	Command string
	Name    string
}

func LoadSpecials(path string) ([]Special, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Special
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		text, _, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(text)
		if len(fields) == 0 {
			continue
		}
		if len(fields) < 5 {
			return nil, fmt.Errorf("%s:%d: want 'ply slot stance command name'", path, line)
		}
		ply, err1 := strconv.ParseInt(fields[0], 16, 32)
		slot, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%s:%d: bad ply or slot", path, line)
		}
		st := strings.ToUpper(fields[2])
		if st != "S" && st != "C" && st != "A" {
			return nil, fmt.Errorf("%s:%d: stance must be S, C or A", path, line)
		}
		out = append(out, Special{Ply: int(ply), Slot: slot, Stance: st, Command: fields[3],
			Name: strings.Join(fields[4:], " ")})
	}
	return out, sc.Err()
}

// specialNormals turns a character's specials into Normal entries in the
// 1000-1999 state range, so WriteCns and WriteCmd handle them like normals.
func specialNormals(all []Special, ply int) []Normal {
	var out []Normal
	state := 1900
	for _, s := range all {
		if s.Ply != ply {
			continue
		}
		height := "High"
		if s.Stance == "C" {
			height = "Low"
		}
		out = append(out, Normal{State: state, Near: s.Slot, Stance: s.Stance,
			Button: "special:", Name: s.Name, Height: height,
			Commands: []CommandSpec{{s.Command, 15}}})
		state += 10
	}
	return out
}
