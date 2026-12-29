# Samurai Shodown II — Online

*English · [Tiếng Việt](ARCHITECTURE.vi.md)*

Play Samurai Shodown II over the internet with rollback netcode, matchmaking,
and NAT traversal, without either player forwarding a port.

The original plan was to rewrite the game in Unity; that route and what it
would take to resume it are described in [`README.md`](README.md#b-rewrite-in-unity--the-original-plan-still-viable).
It was abandoned because reimplementing a 1994 fighting game's physics,
hitboxes, and frame data from scratch is a multi-year effort, and rollback
netcode is far harder to retrofit than to inherit. Forking a mature
MUGEN-compatible engine that already has GGPO integration gets to a playable
online game far sooner.

---

## 1. Layout

This is a **multi-module** repository, not a monorepo with one build. Each Go
module is independent and versioned separately.

The repository root is `SamuraiOnline/`. Everything SNK owns lives one level
**above** it and is therefore outside the repo by construction, not merely by
`.gitignore`:

```
Samurai/                      workspace root, not tracked
├── Game/                     original game data
├── Decompiled code/          Ghidra output of SAMURAI2.EXE
├── Samurai.rep/              Ghidra project
├── Screenpack/               third-party MUGEN art
├── SamuraiAssets/            sprites extracted by sprtool
├── SamuraiShodown-XMatStudio/  student project, source for chargen
└── SamuraiOnline/            <- git repository root
```

| Path | Module | What it is |
|---|---|---|
| `Ikemen-GO/` | `github.com/ikemen-engine/Ikemen-GO` | Fork of the engine. Runs the game. |
| `ggpo/` | `github.com/ikemen-engine/ggpo` | Fork of the rollback library. |
| `SamuraiLobby/` | `samurai/lobby` | Matchmaking + NAT traversal server. |
| `SamuraiTools/chargen/` | `samurai/chargen` | Builds Ikemen characters from C++ animation tables. |
| `SamuraiTools/sprtool/` | `samurai/sprtool` | Reverse-engineers and extracts the original game's sprites. |
| `SamuraiTools/stagegen/` | `samurai/stagegen` | Converts user-supplied `.BGR` stages and `.WAV` tracks into Ikemen stages. |
| `SamuraiTools/samgen/` | `samurai/samgen` | Builds Ikemen characters for the whole SamSho II roster from the user's own `SAMURAI2.EXE`, `GAME1.PRG` and `.SPR` files. |
| `SamuraiTools/ghidra/` | — | Ghidra scripts that recover the translated 68000 code in `SAMURAI2.EXE` (see §5). |
| `deploy/` | — | systemd unit and defaults for running the lobby as a service. |
| `unity-prototype/` | — | Abandoned Unity attempt. Kept for reference only. |

Both forks are **vendored**, not submodules: their upstream checkouts had
detached heads and uncommitted work, so the files are committed directly here.
Upstream commits, for rebasing later:

| Fork | Upstream | Commit |
|---|---|---|
| `ggpo/` | `github.com/ikemen-engine/ggpo` | `b08e7d27b7f20d7bb5bf5e20beb655060e82769a` |
| `Ikemen-GO/` | `github.com/ikemen-engine/Ikemen-GO` | branch `develop` |

### Why two forks

`ggpo` had to be forked because `transport.Connection` references
`ggpo/internal/messages`, and Go forbids importing another module's `internal`
package. Implementing the interface from outside is impossible — this was
verified empirically, not assumed. The fork carries two changes:

```go
// ggpo/transport/udp.go
func NewUdpWithConn(h MessageHandler, conn net.PacketConn, localPort int) Udp
```

That lets the game hand GGPO a socket that has already been through NAT
traversal, instead of GGPO binding its own.

```go
// ggpo/internal/polling/poll.go
const MaxLoopSinks = 4 + 32 + 1
```

The loop-sink buffer was 16 while `MaxSpectators` claimed 32, so the host
panicked once the fifteenth watcher joined. A test found it; the constant now
covers every endpoint that can register a loop.

`Ikemen-GO/go.mod` wires it up:

```
replace github.com/ikemen-engine/ggpo => ../ggpo
```

---

## 2. How a match is established

```mermaid
sequenceDiagram
    participant H as Host
    participant L as SamuraiLobby
    participant G as Guest

    H->>L: POST /api/session (opens UDP socket, keeps it warm)
    G->>L: POST /api/session
    H->>L: POST /api/rooms/create
    G->>L: POST /api/rooms/join
    H->>L: POST /api/match/start
    Note over H,G: both poll /api/poll for the peer's observed address

    H->>L: POST /api/relay/allocate (key, slot, udp+tcp ports)
    G->>L: POST /api/relay/allocate (same key, other slot)

    rect rgb(240,248,255)
    Note over H,G: 1. UDP path — GGPO inputs
    H-->>G: hole punch (IKPUNCH1)
    G-->>H: hole punch
    Note over H,G: on failure, both send via UDP relay
    end

    rect rgb(255,248,240)
    Note over H,G: 2. TCP path — match setup
    H->>L: dial TCP relay ("IKTCPRLY" + key + slot)
    G->>L: dial TCP relay
    L->>L: splice the two streams
    H-->>G: IKEMENGO handshake
    end
```

Two independent paths, because they have different requirements:

- **UDP** carries GGPO inputs. Latency-critical, so direct is strongly
  preferred and the relay is a last resort.
- **TCP** carries match setup (and, if rollback is disabled, *all* inputs).
  A direct link needs the host to accept inbound connections, which is exactly
  what a player behind NAT cannot do, so the lobby path always uses the relay.

### The socket-reuse constraint

A NAT maps each **source port** separately. Probing from a throwaway socket
reveals a mapping the game will never use. So the UDP socket is opened when the
player enters the lobby, kept warm with periodic discovery packets, and only
handed to GGPO once a path is chosen. This is why `NewUdpWithConn` exists.

---

## 3. Wire protocols

### UDP relay (`SamuraiLobby/relay.go`)

| Byte 0 | Payload | Direction |
|---|---|---|
| `0x01` | padding, min 64 bytes | client → server, address request |
| `0x81` | `[len][ip][port BE16]` | server → client, observed address |
| `0x02` | `[16-byte key][slot][data]` | client → server, relay data |
| — | `data` only | server → peer, header stripped |

The 64-byte minimum on address requests stops the server being used as a
traffic amplifier for spoofed sources: the reply must never be larger than the
request.

Because the relay strips its header before forwarding, the peer receives
untouched payloads and GGPO can treat the relay address as if it were the
opponent.

### TCP relay (`SamuraiLobby/tcprelay.go`)

Fixed 25-byte header, then the stream is spliced verbatim:

```
"IKTCPRLY" [16-byte key] [slot]
```

The key is the one already issued by `/api/relay/allocate`, so no new
credential is introduced. Unknown keys are rejected — otherwise two strangers
who agree on a random key could use the server as a free proxy.

### HTTP API (`SamuraiLobby/api.go`)

```
POST /api/session          -> id, token, udpToken, relayHost, relayPort
GET  /api/rooms            -> rooms[]
POST /api/rooms/create     -> room
POST /api/rooms/join       {roomId, spectator}
POST /api/rooms/leave
POST /api/match/start
POST /api/match/manifest   {manifest}  (host only)
POST /api/poll             -> self, room, match
POST /api/relay/allocate   -> host, port, tcpPort, key, slot
GET  /healthz
```

Spectators take a seat that is separate from the two player slots, so a room
stays joinable while people watch. Only the host is told where the watchers
are, because only the host streams frames to them, and only the host may
publish the manifest that tells watchers which fight to load. The relay has
two slots, so watchers are refused one: they follow the punched UDP path or
not at all.

Security decisions worth keeping:

- The client IP always comes from `RemoteAddr`, never from the request body.
  `X-Forwarded-For` is honoured only under `-trust-proxy`.
- `udpToken` is separate from the HTTP bearer token, so the token that travels
  in cleartext UDP cannot be replayed against the HTTP API.
- Tokens come from `crypto/rand`.
- Relay sessions are capped: 64 MiB, 60 s idle, 2 h lifetime.

---

## 4. Engine fork — files added or changed

| File | Status | Purpose |
|---|---|---|
| `src/lobby.go` | new | Lobby client. All HTTP runs off the game loop. |
| `src/netpath/transport.go` | new | NAT session, hole punching, UDP `relayConn`, `DialRelayStream`. Its own package so it builds without cgo. |
| `src/netpath/handshake.go` | new | The token both peers exchange before a setup stream is trusted. |
| `src/nettransport.go` | new | Aliases `netpath` into `package main`, so engine call sites stay unchanged. |
| `cmd/netcheck/main.go` | new | Standalone, cgo-free checker for the network path between two machines. |
| `src/netplay.go` | changed | `conn` is now `net.Conn`; added `AcceptRelayed`/`ConnectRelayed` and the direct-first `AcceptDirectThenRelay`/`ConnectDirectThenRelay`. |
| `src/rollback.go` | changed | `InitP1`/`InitP2` call `natRemote` and `initGGPOConnection`; added `InitSpectator` and `attachSpectators`. |
| `src/script.go` | changed | `enterNetPlay` uses shared `netPlayBegin()`. |
| `src/samsho2.go` | new | Rules of the original that Ikemen lacks: bodies that push, slow motion after a hit, and the exact point where a hit lands (for its spark). Only characters that ask for them (constant `push.step`, map `_iksys_hitslow`) get them. |
| `src/char.go` | changed | Calls the body rule before the stock push; half speed while bodies touch. |
| `src/image.go` | changed | Reads a `.sff` into memory before parsing it, for faster loading. |
| `src/config.go` | changed | `Netplay.LobbyURL`, `Netplay.LobbyName`. |
| `src/system.go` | changed | calls `lobbyScriptInit(l)`; runs the hit slow motion each tick. |
| `external/script/lobby.lua` | new | Lobby browser screen, spectator entry, manifest publishing. |
| `external/script/main.lua` | changed | `lobbybrowser` handler; `f_connect` takes a relay role. |
| `data/ikemen1/system.def` | changed | `ONLINE LOBBY` menu entry. |
| `data/select.def` | changed | Ikemen's sample characters removed from the roster. |

### Lua bindings (`src/lobby.go`)

```
lobbyConnect  lobbyDisconnect  lobbyStatus   lobbyRooms
lobbyCreateRoom  lobbyJoinRoom  lobbyLeaveRoom
lobbyMatch    lobbyMarkPlaying  lobbyEstablishPath
lobbyNatMode  lobbyLocalAddr    lobbyRelayStream  lobbyEnterNetPlay
lobbySpectateRoom  lobbyPublishManifest  lobbyManifest  lobbyEnterSpectate
```

---

## 5. Asset pipeline

### `sprtool` — original game sprites

The `.SPR` format was reverse-engineered from the decompiled blitter, not
guessed. Full spec is in `/memories/repo/samsho2-formats.md`.

```
Container (magic 0x1053):
  0x00 u16 magic   0x02 u16 count   0x04 u32 dataSize   0x08 n*12 records
Record (12 bytes):
  u16 type(0=sprite,1=empty)  u16 palette bank  u16 w  u16 h  u32 offset
Pixels (from FUN_004dc8e0):
  per row: [u16 rowByteLength incl. prefix][control bytes]
  b & 0x80  -> literal run of (b & 0x7F) indices
  else      -> skip b transparent pixels
Palette:
  4bpp; bank is an index into a 4096-entry RGB555 table
  table found at GAME1.PRG + 0x14000 (6 snapshots of 4096 entries)
```

Result: 12,472 sprites from 17 character files, 0 failures.

### `chargen` — playable characters

Converts the X-Mat Studio C++ animation tables into an Ikemen character
(`.def`, `.sff`, `.air`, `.cns`, `.cmd`).

Two things that are easy to get wrong and are pinned by tests:

- The `.def` **must** list `st = <base>.cns`. Ikemen's `Compile()` reads only
  `cmd`, `stcommon`, and keys matching `^st[0-9]*$` — never `cns`. Without it
  every state is silently ignored and the character has no moves.
- A character must **not** define states 0/10/11/12/20/40/50/52. Ikemen ships
  correct versions in `data/common1.cns.zss`, and the engine drives the
  transitions between them (`char.go`, "Perform basic actions") — but only
  while `ctrl` is set. Redefining them broke walking and standing up.

Those common states also name animations by hard-coded number, and a character
missing one enters a state with no art — if the state also waits on `animTime`,
it never leaves. This bit twice, first walking then guarding, and both times it
was found by playing rather than by testing. `commonanims_test.go` now reads
the numbers straight out of `common1.cns.zss` instead of repeating them, so a
new reference fails the build rather than the match. `chargen` fills the gaps
by aliasing missing numbers onto the closest existing frames; transitions the
engine waits on get an explicitly finite duration.

### `samgen` — the SamSho II roster from the original game

The PC release is the arcade 68000 program translated to x86 by hand. Its
routines rarely call each other: a routine stores the address of the next one
in the current object and returns, so Ghidra's default analysis reaches 14% of
`.text`. `SamuraiTools/ghidra/SeedTranslatedCode.java` seeds a function at
every pointer into `.text` held in data or in an instruction operand and
repeats until nothing new appears: 5,199 functions, 62.6% of `.text`, the rest
being tables. The emulated registers live at `0x614DA0` (D0-D7) and `0x614DC0`
(A0-A7); A6 is the current object.

Everything below was read from that code, not guessed:

| What | Where | Format |
|---|---|---|
| Animation scripts | `PLY_xx.PRG`, embedded in the EXE (file table at VA `0x706908`), loaded at `0x521060` / `0x52B060` | `u32 offset[n]`, then frames: `b0` (bits 0-5 command slots, 6-7 pieces-1), `time`, `u16 flags`, commands, `u16 sprite[pieces]`. Interpreter `FUN_0041ffc4`. |
| Commands | jump table `0x42014F` | `00` end/hold, `04` loop, `08`/`0C` one-shot calls (sound/effect), `10` set `+0x78`, `20` move s9 dx/dy per tick, `24` boxes |
| Boxes | collision `FUN_004712b0` | 6 bytes: `u16 attr` (bit 7 of byte 0 = attack list `+0x26`, else body list `+0x3A`), then `a b c d`: x `4a..4a+4b`, y `4c..4c+4d`, mirrored to `-(4a+4b)` when facing left. Attack list is cleared every tick; the body list persists. |
| Pivots | `GAME1.PRG + 0x8000`, 3 bytes per global sprite number | 10-bit signed x/y; sprite top-left at `pos - pivot` |
| Piece order | tables `0x4204B2`/`0x4204D2`, priorities `0x420214` | sprite list kept sorted by priority by `FUN_00420b92` |
| Sprite numbers | `.SPR` record index | global `0..0x3FFF`; `PLY_n` draws from `F0C(n+1).SPR`, the bosses also from `F1400`-`F1A00` |
| Hit spark | box attribute, second byte `& 0x1F`; table `0x4735E7`, 4 bytes a kind | {flags, spark animation, blood (`0x80` up: puffs), 0}, animations of class 0x13, shown in the middle of the overlap of the two boxes (`0x471882`, task `0x47327E`) |
| Effects | started by `0x46C820`, number in D0, tasks in the table at `0x46C921` | dust of a fall `0x46CC21`, dust of a run and other one-shot animations `0x48C9C3`, afterimages, smoke, pieces. An object shows an animation of class `+0x64`: the fighter's number, or 0x13 for the common art |
| Fight palette | `GAME1.PRG` snapshots | lines 0x00-0x0F from snapshot 0, 0x20-0xCF from snapshot 1; an object with bit 3 or 5 of `+0x88` set has its entries cut to 9 or 8 bits (`0x4DC825`; blood, with the red blood option `0x770AF8`) |
| Damage | box attribute; rule `0x46A722` | low 7 bits of byte 0, **halved** (`0x471F5E`), out of a 128-unit life bar (quick slash 11, strong slash 21-22, quick kick 6); x exposure / 128, where exposure is byte 3 of the victim's action descriptor (128 standing, 147-198 during an attack: a counter hit) less `0x4A586C[life/4-1]` (much less damage near death). The first box of the list that touches counts. A guarded hit costs 2 or nothing, by the flags at `0x4735E7`; attribute `0x4080` (damage 0) is the proximity box that makes the opponent guard |
| Player input | `0x77FD94` (Neo Geo BIOS layout, from the PC keyboard/joystick by `FUN_00412790`), copied each tick to object `+0xE9` held / `+0xEB` pressed / `+0xED` released by `0x45DA57` | bit 0 up, 1 down, 2 back, 3 forward (left/right swapped when facing left, `+0x7F`), 4-7 A B C D. The PC keys only feed this byte; nothing past it knows about them |
| Command tables | reader `0x4A1F52`; pointer for character n at `0x4D5482 + 4n` | up to 32 entries `{u32 steps, u8 flags, u8 id, u8 mode, u8 handler}`; steps `{u8 mask, u8 value, u16 frames}` ended by mask 0, matched as `(input & mask) == value` on held directions plus buttons pressed or released; flags bit 0 = first step held (charge); mode `0xFF` or armed 0 / disarmed 1 (`+0xF4`); handler indexes `0x4A2354` (specials write the id to `+0xF7`, system actions to `+0xE6`). Later entries overwrite earlier ones |
| Action scripts | descriptors `0x46C392`: pointer at `4*((n*2+disarmed)*8+kind)`, then 8 bytes per action id; runner `0x46AFCB` | script = steps `{u32 handler, u16 arg}` from `+0xF9`; `arg < 0x8000` is the animation (`0x4000` set: low 10 bits); handlers advance `+0xF9` or end the action (`0x48D252`, `0x48D277`, ...). Kind 1 ids: 0x01/06/0B/10/15/1A standing A B A+B C D C+D, 0x1F-0x24 far, 0x02/07/0C/11/16/1B crouching, 0x03/08/0D/12/17/1C air; 0x25 up specials. Kind is offset by `+0xF3` (far from the opponent) |
| Player palettes | `FUN_00422da2`/`FUN_00422fa1`: slot byte table `0x422D90`, pointer table `0x422F11` | eight palettes per player into banks `0x100`-`0x170`, from `GAME1.PRG + 0x14200 + 0x200*slot` (`+0x100` for the second colour set) |
| Physics | integrators `FUN_0041d500`/`FUN_0041d536` | x/y at object `+0x4E`/`+0x50`, velocity `+0x52`/`+0x56` in 8.8 fixed point, acceleration `+0xD0`/`+0xD2`; the player code's ground line is y `0xE0` |
| Action kinds | `+0xE7` selects the descriptor row (`0x46C392`) | 0 movement/system (direction table `0x46BFA2`: from standing up 6, down 0x0B, back 2, forward 1, up-back 9, up-forward 8; from crouching neutral 0x0A), 1 attacks and specials, 3 hit reactions (shared), 4 throwing, 5 being thrown, 6 round end. Attack buttons go through `0x46BBA6` |
| Throws | check `0x4AA6EA`, start `0x4AAB79` | hold forward/back + B, A+B, D or C+D (types from `0x469830`, allowed by `0x4AA9B2`) within the range in GAME1 at `0x549E32` (per character, Haohmaru 59 px); thrower kind 4 / victim kind 5, id from `0x4AAE13` (B 0, A+B 1, D 2, C+D 3); a victim that is Earthquake or Kuroko always gets 4. Air throws (`0x4AAE96`, Nakoruru, Hanzo, Galford, Sieger): hold down + B or A+B, both airborne, opponent inside the box at `0x4AB42C + 4n`; ids 7/8 (`0x4AB5BC`), 9/10 on the big victims |
| Reaction per attack | `0x471BBA` | victim's reaction = word of `0x4AF5B0` row (class + rank), rank = byte 6 of the attack's descriptor, class = `0x471B99[hi & 0x1F]` with hi the attack box's high attribute byte (copied to the victim's `+0x116`); standing victim +4, or +8 when hi has bit 7; air +12. Normals mostly give 1; specials their own (0x47 knocked down, 0x82 thrown high, 0x4D ...) |
| Hit reactions | params `0x4A4D68`, 16 bytes per kind-3 id; slide `0x45DC74` | +0 hit pause (into `0x770AD4`), +4 slide speed (`+0xB4`, slows 0x100 a tick), +6 more pause; ids 1-3 standing light/medium/heavy (pause 7/13/23, slide 9/12/14 ticks), 4-6 low, 7-9 crouching, 0x13 knocked away, 0x16 knocked down |
| Velocities | `FUN_0048CA54`, table pointer for character n at `0x4A34E2 + 4n` | `{s16 vx, s16 vy}` per index; D0 = flags<<8 \| index (0x20 clear: index + 0x10; 0x10 clear: airborne; 0x08 next step; 0x04 end action; 0x02 return only). Index 0/1 walk forward/back, 2/3/4 jump forward/back/up, 5 gravity (vy, added every airborne tick at `0x46B4B8`: Haohmaru 131/256, Earthquake 173/256) |
| Projectiles | spawner `0x4781C0` (D0 = type), type table `0x4783E1` (24-bit handler + class byte), 4 slots per player at `0x770AA6`/`0x770AB6` | a 'TAMA' task copying the owner's position and facing; its handlers pick animations from per-type tables by strength (`+0xF0`) and speeds from the owner's velocity table. The scheduler (`0x415F6A`) runs the handler, then the class routine from `0x416097` (move, accelerate, animate) |
| POW and rage | gauge `0x45DE9B`, hit gain `0x469F3E`, damage scale `0x46A8C4` | each hit taken adds `0x4A5788[n]` (Haohmaru 4) to the gauge `+0xF0`, one unit a tick up to 0x20; full, rage lasts `0x4A57AC[n]` ticks (`+0xB8`, Haohmaru 532), a rage special ends it; damage x (`0x4A58B0[life/16-1]`, 0x80..0x99, + `0x4A58C0[n]` in rage) / 128 |
| Sounds | request `0x419EEC` (D0) -> code `0x419F57[D0]`; driver `FUN_004D9620`, `FUN_004D98E0` | `SND_xx.PAT` (embedded): 10-byte entries `{u16 code, u16 start, u16 end, 0, 0}`; the sample is bytes `start*0xA6` to `end*0xA6-4` of `DATA/SND_xx.WAV` (8-bit mono 11025 Hz). Each character's own bank is `SND_xx`; `SND_17` holds shared effects |
| Round start and end | `0x4270ED`, `0x48D809`, `0x48EB15` | kind-6 actions: winner from `0x427163` (0-3 / 4-7), loser 8, 9 or 0x0B (`0x42707F`), a winner with at most 0x10/0x80 life 0x0D; the round start puts both in 0x0C (ready stance) |
| CPU opponent | task `ENE-SEQ` (`0x48FF02`, made in the player set-up when the side is not human) | picks a pattern (`+0x66`) from weighted tables by the situation, then plays it from `0x547318` (pattern -> script, 4 tries) and `0x548318` (script: 4 steps of {input byte, frames}) into the player's `+0xE9` (`0x4927B0`). Not ported |
| Losing the weapon | `0x4AFF61` | sets `+0xF4` (never the bosses) and drops the weapon (effect 0x38); called by the reactions of the rage specials (0x4D, 0x52, 0x50, 0x51, ...). Disarmed, the descriptor row for disarmed applies and walking over the weapon + A/B picks it up (action 0x14, `0x46979B`) |

`samgen -game DIR -all -out Ikemen-GO/chars` writes `ss2_00` ... `ss2_11`
(17 characters) with every script as action `1000 + slot`, exact frame times
(`time + 1` ticks), body and attack boxes, and in-move movement as `PosAdd`.
`-sheet`, `-preview`, `-summary` and `-dump` exist to check all of this by eye.

Slots are mostly shared across characters (even = armed, odd = disarmed), but
each character's normals are read from its own action descriptors, and any
slot without an attack box in that character's scripts falls back to the
common layout. (An earlier hand-made address table had Haohmaru, Nakoruru and
Hanzo rotated; the descriptors settle it.) Stand, walk, jump, guard and hit
slots come from the game too (`gameroles.go`): the movement actions the
direction table picks and the kind-3 reactions, traced per character;
`-roles FILE` still overrides them.

Special moves come from the command tables: each entry becomes a `.cmd`
command (`D, DF, F, x`, charges as `~15DB, F, x`, mashes as repeated presses)
and, per action id, a state that plays the animations its script shows in
order. `analyzeStep` decodes each step's x86 handler (golang.org/x/arch) to
see where the script ends, stops at the next script's start, and picks up
animations a handler sets itself. Air specials (handler 2) are `statetype =
A`, rage specials (handlers 0x0D-0x0F, POW full) need and spend 1000 power,
and B+C is the taunt. Disarmed-only entries are left out. `-commands` prints
the result for one character; `-moves FILE` can still add moves by hand.
Projectiles are found and measured by running the game's own code: `emu.go`
interprets the translated x86 (the subset it uses), with the animation
interpreter, collision and task creation replaced by samgen's own models.
`proj.go` runs a special's spawning step for each animation frame to find
when and what it spawns, then runs the projectile for up to 120 ticks of the
scheduler and records animation, position and velocity. The first animation
with an attack box becomes an Ikemen `Projectile` (offset, velocity,
acceleration, lifetime, damage); effects without attack boxes are skipped.
Walk, jump and gravity come from the velocity table.

`TraceAction` runs a whole player action the way the main loop does (the
script runner `0x46AFCB`, motion, animation) and records it tick by tick.
Specials use that run when it completes (222 of 238): the state changes
animation and moves (`PosAdd`) on the game's ticks and ends when the game's
action ends, so jumps, dashes and landings follow the original. The others
fall back to the script walk. Throws (`throws.go`) become a thrower state
with an unblockable HitDef that sends the opponent to its own "thrown" state
(880 + id, `p2getp1state = 0`); HitDefs take pause, slide time, slide
speed and hit time from the reaction each attack really causes
(`reactions.go`); for the reactions of their own, the HitDef sends the
victim to state 6000 + id, which every character has: its own traced run of
that reaction. Handler 0x10 (the long motions + button) is a 300-tick stance
(animation 82), generated as such. Specials whose run changes with the
opponent close (Genjuro's rushes) get a close variant, tried first within
40 px. A projectile's animation once it stops hitting becomes its
`projremanim`.

Hits are emulated too. `TraceDuel` runs a match as the game does: both
players as the game's player tasks (`0x45C800`: input, command reader,
actions), the real animation interpreter (`FUN_0041FFC4`, with the PLY files
loaded at `0x521060` + base, tables `0x614E68`/`0x520FE0`, and the sprite list
reset as at `0x415E43`) so the attack and body box lists are the game's own,
spawned tasks (projectiles), and the `-ATR CHK` task (`0x471576`), which finds
the hits and applies them. Each ground special is run against a standing
opponent at increasing distances until it hits; where the attacker's run
changes after the hit, the rest of that run becomes an internal state the
special switches to on `MoveHit`, resuming the same animation frame.
Specials whose run could not be traced alone take the duel's miss instead.

The same duels supply the sounds: every request the attacker makes becomes a
`PlaySnd` on its tick, the one on the hit tick the HitDef's `hitsound`, and
what the opponent says once hit its voice for that reaction (custom reaction
states; the basic ones through state -2). The samples are cut from the banks
into the character's `.snd`. Win (180/181, one of two), lose by time over
(170), draw (175), the weary win (182) and the intro (190, the ready stance)
play the kind-6 scripts. POW, rage and the damage scale
run in state -2 (the power bar shows the POW gauge); rage specials need rage
and end it. Reactions that disarm set `var(52)`; bare-handed, the states use
the disarmed animations (normals: the disarmed descriptor row; movement:
state -3), armed-only specials are refused, and A or B near the dropped
weapon picks it up (state 1500). Portrait 9000,0 is the face from the game's
select screen, 9000,1 the standing pose. The select screen (`selectart.go`) is
the game's own: landscape `B100.BGR` record 0x23, faces and cursors `F1400.SPR`
0x3957-0x3967, places from `0x4246EF`. The screens before and after a match,
Continue and Game Over (`screens.go`) are drawn by a Lua module of the motif,
`screens.lua`, which follows the game's scripts tick by tick; its art is the
animations of class 0x13 (tables at `0x520FE0`, offsets from `0x521060`).

Bodies and slow motion (`bodies.go`): the size boxes are the game's push boxes
(`0x473F3C`), and actions whose descriptor says so have no body, such as Ukyo's
dash slash, which runs through the opponent. A hit holds every other tick of the
match for a time that grows with the damage (`0x4A55D8`), which is what leaves
time to chain. The engine side is `src/samsho2.go`.

What a hit looks like comes from the game's tables too. `attackReaction` in
`ikemen.go` picks the victim's pose (high or low, light to hard) by the reaction
the attack causes, not by its damage; a frame whose boxes hit differently gets
one HitDef per box, chosen by distance. A victim in the air flies off and lands
on its feet (states 6010-6012). `sparks.go` runs the game's own spark task for
every kind and writes the spark, blood, drops, puffs and clash of blades as
Explods, which go on during the freeze; the engine passes the point and the kind
in the maps `_iksys_hitx`, `_iksys_hity`, `_iksys_hitspark`. Ukyo's dash slash
leaves images behind (`marker.go`).

What else a special or a reaction puts on screen (dust, smoke, afterimages,
shell cases, Ukyo's apple, pieces of a broken weapon) is in `effects.go`. It runs
the action in a duel with every task it starts, notes each task's picture and
place tick by tick, and writes one Explod a task whose action has the path in its
frame offsets, so any motion comes out exact. Effects seen only in a run that hits
go to the hit branch, or wait for `MoveHit`. Effects a projectile leaves go when it
lands. An effect's own attack boxes, if any, are not written: it is only shown.

Palettes come from the player palette store above. Sprites are written as
8-bit paletted PNG (SFF format 10): indices 1-128 are the player's eight
palettes, 129-255 the fixed colours, and both of the game's colour sets ship as
palettes 1,1 / 1,2 and `pal1`/`pal2` `.act` files, so player 2 gets the second
set by palette swap. A test checks the indexed sprites against direct RGBA
composition pixel for pixel. `paldump` (Windows) can still
copy palette RAM out of a running `SAMURAI2.EXE` for `samgen -palram`.

`-register Ikemen-GO/data/select.def` adds the characters to the select screen
inside a marked block, named after their fighters; `-unregister` removes it,
and CI refuses a `select.def` that still contains it.

### `stagegen` — user-supplied stages and music

Decodes the `.BGR` background planes using the eight-row-per-scanline layout
and palette-index interpretation recovered from the original renderer, then
writes Ikemen `.sff` and `.def` files. No game images or audio are tracked: generated output
under `Ikemen-GO/stages/samsho2/` is ignored and must not be distributed.

Each fighter's home stage becomes `B0nn` (`nn` = character number + 1, hex). Its
layers, far-plane scroll mode and palette come from tables in `SAMURAI2.EXE`
(`layout.go`, `stagepal.go`); placement, floor line (208 of 224) and the 0.6875
zoom-out were checked against frames of the running game. The original switches
between its two zoom levels, while Ikemen zooms gradually with the distance.

---

## 6. Controls

Four-button Neo Geo layout, matching the arcade original.

| Function | Neo Geo | P1 | P2 |
|---|---|---|---|
| Move | — | W A S D | arrows |
| Quick slash | A | J | KP_1 |
| Power slash | B | K | KP_2 |
| Strong slash | A+B | L | KP_3 |
| Quick kick | C | U | KP_4 |
| Power kick | D | I | KP_5 |
| Strong kick | C+D | O | KP_6 |
| Pick up sword | — | P | KP_7 |
| Start | — | Space | KP_0 |

Buttons map to `x y z a b c` in MUGEN order — punches on `x y z`, kicks on
`a b c`. Getting this backwards is an easy mistake; `keyconfig_test.go` guards
it. Note that `StringToKeyLUT` is only populated by `initLUTs()`, so any test
touching key names must call it first.

---

## 7. Build and run

Building needs Linux; on Windows either take the release build or build inside
WSL or MSYS2. Paths are relative to the repository root. `$GAME` is wherever you
keep your own copy of the game data, and `$XMAT` the X-Mat Studio checkout —
neither belongs in this repository.

```bash
# Engine. These flags are mandatory.
cd Ikemen-GO
GOFLAGS=-mod=mod GOEXPERIMENT=arenas CGO_ENABLED=1 go build -o Ikemen_GO_Linux ./src

# Run under WSLg
DISPLAY=:0 WAYLAND_DISPLAY=wayland-0 XDG_RUNTIME_DIR=/mnt/wslg/runtime-dir \
  ./Ikemen_GO_Linux -p1 jubei -p2 jubei2 -s kfm

# Lobby server
cd SamuraiLobby
go run . -addr :8080 -relay-addr :8081 -relay-tcp-addr :8081 -relay-host <public-ip>

# Regenerate characters
cd SamuraiTools/chargen
go run . -src "$XMAT/ModulePlayer.cpp"  -sheet "$XMAT/Game/Assets/Sprites/jubei.png" \
  -out ../../Ikemen-GO/chars/jubei  -name Jubei      -base jubei
go run . -src "$XMAT/ModulePlayer2.cpp" -sheet "$XMAT/Game/Assets/Sprites/Jubei2.png" \
  -out ../../Ikemen-GO/chars/jubei2 -name "Jubei 2P" -base jubei2

# Extract original sprites
cd SamuraiTools/sprtool
go run . -f "$GAME/DATA/F0C01.SPR" -x ./out/F0C01 \
  -pal "$GAME/DATA/GAME1.PRG" -palbase 81920
```

Build dependencies: `golang-go git pkg-config make nasm yasm build-essential
libxmp-dev libsdl2-dev libgtk-3-dev libavformat-dev libavcodec-dev libavutil-dev
libswresample-dev libswscale-dev libavfilter-dev`

### Tests

```bash
(cd SamuraiLobby         && go test ./...)
(cd SamuraiTools/sprtool && go build ./...)
(cd SamuraiTools/chargen && CHARGEN_SOURCE="$XMAT/ModulePlayer.cpp" go test ./...)
(cd Ikemen-GO && GOFLAGS=-mod=mod GOEXPERIMENT=arenas CGO_ENABLED=1 \
  go test ./src/... -count=1 -vet=off)
```

`samgen` also has tests that compare the port with the original: some run the
EXE's own routines in the emulator, others read a recording of the running game.
They need the user's own files and are skipped without them:

```bash
(cd SamuraiTools/samgen && SAMSHO2_GAME=/path/to/Game SAMSHO2_REC=/path/to/capture/play1 \
  GOFLAGS=-mod=mod go test -count=1 .)
```

### Checking the network path between two machines

The engine links SDL, FFmpeg and GTK, so its test binary needs some 200 shared
libraries and cannot simply be copied onto another machine. `cmd/netcheck`
imports only `src/netpath`, which is why that package exists: it is pure Go, so
the checker cross-compiles to one static file that runs anywhere.

```bash
cd Ikemen-GO
CGO_ENABLED=0 go build -o netcheck ./cmd/netcheck
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o netcheck.exe ./cmd/netcheck
```

Run it on both machines against the same lobby and room:

```bash
./netcheck -lobby http://<lobby-host>:8080 -role host  -room check
./netcheck -lobby http://<lobby-host>:8080 -role guest -room check
```

It reports `PUNCHED` or `RELAYED`, and confirms the match-setup stream carries
bytes intact. This exercises the same code the engine uses, so a failure here
is a real failure.

There is also a live check that drives the engine's own `LobbyClient`, skipped
unless a server is named:

```bash
SAMURAI_LIVE_LOBBY=http://<lobby-host>:8080 SAMURAI_LIVE_ROLE=host \
  go test ./src -run TestLiveLobby -v -count=1 -vet=off
```

---

## 8. Status

### Working

- Lobby server: sessions, rooms, matchmaking, polling — 25 tests
- UDP hole punching with relay fallback. Verified between two machines with one
  layer of NAT between them: punched in ~200-350 ms, setup stream intact
- TCP relay for match setup, direct-first with a relay fallback
- Engine builds and runs; lobby browser reachable from the main menu
- `chargen`: Jubei + Jubei 2P, 100+ animations, 18 attacks, 3 specials — tested
- `samgen`: all 17 SamSho II characters from the original data, ~500 actions
  each with exact frame timing and boxes; all load and compile in the engine
  (`samgen_chars_test.go`)
- `sprtool`: `.SPR` fully decoded, 12,472 sprites extracted with true colour
- SamSho mechanics: POW gauge on damage, rage at POW ≥ 2500, disarm and rearm
- Spectator mode, via `ggpo.NewSpectator`
- CI on every push (`ci.yml`), Linux and Windows builds on tags (`release.yml`)
- `cmd/netcheck`: runs the real NAT and relay code as a standalone, cgo-free
  binary, so the network path can be checked from any machine

### Not working / not done

| Gap | Notes |
|---|---|
| **Never tested across the internet** | Punching works between two machines through one NAT, but every test so far has been on one LAN. A symmetric NAT or CGNAT, which is what most home connections now give out, is a much harder case and is still unproven. |
| **The game itself has never been played over the network** | `netcheck` proves the path opens. It says nothing about character select syncing, rollback behaviour or desync. |
| **Moves follow the game's runs, not live code** | Each special is one run without a hit (far, and 40 px close) plus, where it differs, one run that hits a standing, idle opponent; branches on held buttons, on a guarding or airborne opponent, or on later hits take the paths those runs took. A projectile is one Ikemen animation at one speed. After the 0x10 stance the game lets forward guard for 15 ticks (`+0x113`); Ikemen has no forward guard. Nothing has been checked by playing yet. |
| **No game AI, screens or music** | The CPU opponent is Ikemen's own: the game's AI task runs in the emulator but stalls without the round sequence around it, so its pattern choice is not ported. The versus and quote screens, story and endings (`END_CV`, the `SQU_xx` text bitmaps) and music are not converted. |
| **Basic hit slides are averaged** | The basic reactions run through Ikemen's common hit states, which slide at one speed; the game slows 0x100 a tick, so samgen uses the speed that covers the same distance. |
| **Spectators do not verify content** | Players compare a content fingerprint before a match; watchers do not. A watcher whose `select.def` differs from the host's will load the wrong fighters, because the manifest carries roster indices. |

---

## 9. Legal

SNK owns Samurai Shodown II and still sells it. This repository must ship the
**engine and tools only**. Game data, extracted sprites, extracted audio, and
the decompiled binary must never be committed or distributed — this is the
ScummVM / OpenRA model: the software is free, the assets are the user's.

`.gitignore` enforces this for new files. Anything already in git history has
to be removed separately.
