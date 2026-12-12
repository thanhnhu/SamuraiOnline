package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Animation numbers are shared slots: every character's PLY file puts the
// same move in the same slot (checked by comparing frame counts and box
// layouts across characters), and even slots carry the sword while the odd
// slot after each is the disarmed version.
//
// What each slot means comes from the game's own actions (gameroles.go).
// The table below, first made by looking at Haohmaru's animations, is the
// fallback for roles that cannot be read. Both can be overridden without
// rebuilding: -roles FILE with lines "ikemen_action game_anim [transition]
// # comment".

type Role struct {
	Action     int // Ikemen action number
	Anim       int // game animation slot
	Transition bool
	Name       string
}

var defaultRoles = []Role{
	{0, 0, false, "stand"},
	{5, 0, true, "turn (no turn animation identified yet)"},
	{10, 50, false, "stand to crouch"},
	{11, 8, false, "crouch"},
	{12, 84, false, "crouch to stand"},
	{20, 4, false, "walk forward"},
	{21, 6, false, "walk back"},
	{40, 22, true, "jump start"},
	{41, 34, false, "jump up"},
	{42, 32, false, "jump forward (somersault)"},
	{43, 38, false, "jump back (somersault)"},
	{44, 34, false, "run jump up"},
	{45, 32, false, "run jump forward"},
	{46, 38, false, "run jump back"},
	{47, 0, true, "jump land"},
	{100, 142, false, "run forward (dash)"},
	{105, 3, false, "hop back (back step, moves -13)"},
	{110, 0, true, "run stop"},
	{170, 0, false, "lose by time over (no animation identified yet)"},
	{52, 0, true, "jump land"},

	{120, 98, true, "stand guard start"},
	{121, 102, true, "crouch guard start"},
	{122, 98, true, "air guard start"},
	{130, 98, false, "stand guard"},
	{131, 102, false, "crouch guard"},
	{132, 98, false, "air guard"},
	{140, 98, true, "stand guard end"},
	{141, 102, true, "crouch guard end"},
	{142, 98, true, "air guard end"},
	{150, 98, false, "stand guard hit"},
	{151, 102, false, "crouch guard hit"},
	{152, 98, false, "air guard hit"},

	{5000, 106, false, "stand hit high light"},
	{5001, 108, false, "stand hit high medium"},
	{5002, 108, false, "stand hit high hard"},
	{5005, 106, true, "stand recover high"},
	{5010, 106, false, "stand hit low light"},
	{5011, 108, false, "stand hit low medium"},
	{5012, 108, false, "stand hit low hard"},
	{5015, 106, true, "stand recover low"},
	{5020, 110, false, "crouch hit light"},
	{5021, 112, false, "crouch hit medium"},
	{5022, 114, false, "crouch hit hard"},
	{5025, 110, true, "crouch recover"},
	{5030, 122, false, "knocked into the air"},
	{5035, 122, true, "air hit transition"},
	{5040, 122, false, "fall"},
	{5050, 122, false, "falling"},
	{5070, 134, false, "trip"},
	{5080, 134, false, "down"},
	{5100, 134, false, "hit the ground"},
	{5110, 134, false, "lying down"},
	{5120, 72, false, "get up"},
	{5200, 106, false, "hit by throw"},
	{5210, 122, false, "thrown"},
}

// Normals: the common layout of the per-character action tables (see
// movetables.go, which reads each character's own table and falls back to
// these). Each button has standing near / standing far / crouching slots,
// checked against the sprites (302/304/306 are kicks, 352 a sweep, 276 the
// big strong slash); the air slots come from the air tables.
type Normal struct {
	State  int
	Near   int // slot used close to the opponent; also the only slot when Far is 0
	Far    int
	Stance string // S, C, A
	Button string // x y z a b c
	Name   string
	Height string
	// Specials only.
	Chain      []int         // slots shown after Near, each once the one before ends
	Rage       bool          // needs a full power gauge, as with a full rage gauge in the game
	Commands   []CommandSpec // motions that start it (Button is then "special:")
	Projectile *Projectile   // thrown by the move, if any
	Path       []PathTick    // the move tick by tick, from TraceAction
	ActionID   int           // kind-1 action id, for the reaction it causes (0: unknown)
	CloseDist  int           // > 0: only when the opponent is this close (P2Dist X)
	OnHit      *HitBranch    // what the move does instead once it hits
	Internal   bool          // reached from another state, never from a command
	StartElem  int           // first animation frame (1-based) for an Internal state
	Sounds     []TickSound   // sounds by tick from the state's start
	HitSound   int           // code played when it hits (0: the common one)
	Disarmed   int           // slot used instead while disarmed (normals)
	ArmedOnly  bool          // the game refuses it without the weapon (mode 0)
	Marker     *MarkerDash   // thrown marker the character dashes after (Ukyo)
	FarDist    int           // > 0: Far comes out from this centre distance (P2Dist X) on
}

type CommandSpec struct {
	Cmd  string
	Time int
}


var defaultNormals = []Normal{
	{200, 230, 232, "S", "x", "standing quick slash", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{210, 250, 252, "S", "y", "standing power slash", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{220, 276, 278, "S", "z", "standing strong slash", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{230, 302, 304, "S", "a", "standing quick kick", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{240, 322, 324, "S", "b", "standing power kick", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{250, 348, 350, "S", "c", "standing strong kick", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{400, 234, 0, "C", "x", "crouching quick slash", "Low", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{410, 254, 0, "C", "y", "crouching power slash", "Low", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{420, 280, 0, "C", "z", "crouching strong slash", "Low", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{430, 306, 0, "C", "a", "crouching quick kick", "Low", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{440, 326, 0, "C", "b", "crouching power kick", "Low", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{450, 352, 0, "C", "c", "crouching strong kick", "Low", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{600, 238, 0, "A", "x", "jumping quick slash", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{610, 258, 0, "A", "y", "jumping power slash", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{620, 284, 0, "A", "z", "jumping strong slash", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{630, 310, 0, "A", "a", "jumping quick kick", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{640, 330, 0, "A", "b", "jumping power kick", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
	{650, 356, 0, "A", "c", "jumping strong kick", "High", nil, false, nil, nil, nil, 0, 0, nil, false, 0, nil, 0, 0, false, nil, 0},
}

func LoadRoles(path string) ([]Role, error) {
	if path == "" {
		return defaultRoles, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	byAction := map[int]int{}
	roles := append([]Role(nil), defaultRoles...)
	for i, r := range roles {
		byAction[r.Action] = i
	}
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		text, comment, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(text)
		if len(fields) == 0 {
			continue
		}
		if len(fields) < 2 {
			return nil, fmt.Errorf("%s:%d: want 'action anim [transition]'", path, line)
		}
		a, err1 := strconv.Atoi(fields[0])
		n, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%s:%d: numbers expected", path, line)
		}
		r := Role{Action: a, Anim: n, Transition: len(fields) > 2 && fields[2] == "transition",
			Name: strings.TrimSpace(comment)}
		if i, ok := byAction[a]; ok {
			roles[i] = r
		} else {
			byAction[a] = len(roles)
			roles = append(roles, r)
		}
	}
	return roles, sc.Err()
}
