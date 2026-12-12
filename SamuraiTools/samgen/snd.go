package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Sounds. A sound request (0x419EEC, D0) becomes a 16-bit code through the
// word table at 0x419F57 and is queued for the sound driver (0x77F000).
// The driver (FUN_004D9620) looks the code up in the PAT tables of the
// loaded banks - SND_xx.PAT, embedded in the EXE, 10 bytes per entry:
// {u16 code, u16 start, u16 end, 0, 0} - and plays bytes start*0xA6 to
// end*0xA6 - 4 of the bank's data from DATA/SND_xx.WAV (8-bit mono
// 11025 Hz PCM; FUN_004D98E0). Each character has its own bank (SND_xx,
// xx its number); SND_17 holds the shared effects.
const (
	soundCodeVA = 0x419f57
	patUnit     = 0xa6
)

type soundBank struct {
	name    string
	entries map[int][2]int // code -> start, end
	pcm     []byte         // the WAV's data chunk
	rate    uint32
}

type Sample struct {
	Code int
	PCM  []byte
	Rate uint32
}

// SoundCode is the driver code for request req.
func SoundCode(e *Exe, req int) int {
	b := e.Bytes(soundCodeVA+2*uint32(req), 2)
	if b == nil {
		return 0
	}
	return int(binary.LittleEndian.Uint16(b))
}

func loadBank(game string, e *Exe, no int) (*soundBank, error) {
	name := fmt.Sprintf("SND_%02X", no)
	pat, ok := e.Embedded[name+".PAT"]
	if !ok {
		return nil, fmt.Errorf("%s.PAT is not embedded", name)
	}
	wav, err := os.ReadFile(filepath.Join(game, "DATA", name+".WAV"))
	if err != nil {
		return nil, err
	}
	pcm, rate, err := wavData(wav)
	if err != nil {
		return nil, fmt.Errorf("%s.WAV: %w", name, err)
	}
	b := &soundBank{name: name, entries: map[int][2]int{}, pcm: pcm, rate: rate}
	for i := 0; i+10 <= len(pat); i += 10 {
		code := int(binary.LittleEndian.Uint16(pat[i:]))
		if _, dup := b.entries[code]; !dup {
			b.entries[code] = [2]int{int(binary.LittleEndian.Uint16(pat[i+2:])), int(binary.LittleEndian.Uint16(pat[i+4:]))}
		}
	}
	return b, nil
}

// wavData finds the data chunk of a PCM WAV file and its sample rate.
func wavData(w []byte) ([]byte, uint32, error) {
	if len(w) < 12 || string(w[:4]) != "RIFF" || string(w[8:12]) != "WAVE" {
		return nil, 0, fmt.Errorf("not a WAV file")
	}
	var rate uint32 = 11025
	for p := 12; p+8 <= len(w); {
		id, n := string(w[p:p+4]), int(binary.LittleEndian.Uint32(w[p+4:]))
		body := w[p+8:]
		if n > len(body) {
			n = len(body)
		}
		switch id {
		case "fmt ":
			if n >= 8 {
				rate = binary.LittleEndian.Uint32(body[4:])
			}
		case "data":
			return body[:n], rate, nil
		}
		p += 8 + n + n&1
	}
	return nil, 0, fmt.Errorf("no data chunk")
}

func (b *soundBank) sample(code int) (Sample, bool) {
	r, ok := b.entries[code]
	if !ok {
		return Sample{}, false
	}
	lo, hi := r[0]*patUnit, r[1]*patUnit-4
	if lo < 0 || hi > len(b.pcm) || hi <= lo {
		return Sample{}, false
	}
	return Sample{Code: code, PCM: b.pcm[lo:hi], Rate: b.rate}, true
}

// SoundBanks are the banks a character's sounds are looked up in, in the
// driver's order of preference: its own, then the shared effects, then
// any other.
type SoundBanks []*soundBank

func LoadSoundBanks(game string, e *Exe, ch int) SoundBanks {
	var out SoundBanks
	seen := map[int]bool{}
	order := []int{ch, 0x17}
	for no := 0; no < 0x20; no++ {
		order = append(order, no)
	}
	for _, no := range order {
		if seen[no] {
			continue
		}
		seen[no] = true
		if b, err := loadBank(game, e, no); err == nil {
			out = append(out, b)
		}
	}
	return out
}

func (bs SoundBanks) Sample(code int) (Sample, bool) {
	for _, b := range bs {
		if s, ok := b.sample(code); ok {
			return s, true
		}
	}
	return Sample{}, false
}

// sndKey is where a code lives in the character's .snd.
func sndKey(code int) (int, int) { return code >> 8, code & 0xff }

// WriteSnd writes the samples as an Elecbyte SND file.
func WriteSnd(path string, samples []Sample) error {
	sort.Slice(samples, func(i, j int) bool { return samples[i].Code < samples[j].Code })
	var out bytes.Buffer
	out.WriteString("ElecbyteSnd\x00")
	putU16(&out, 0)
	putU16(&out, 1)
	putU32(&out, uint32(len(samples)))
	putU32(&out, 512)
	for out.Len() < 512 {
		out.WriteByte(0)
	}
	for i, s := range samples {
		wav := wavFile(s)
		next := uint32(out.Len() + 16 + len(wav))
		if i == len(samples)-1 {
			next = 0
		}
		g, n := sndKey(s.Code)
		putU32(&out, next)
		putU32(&out, uint32(len(wav)))
		putU32(&out, uint32(g))
		putU32(&out, uint32(n))
		out.Write(wav)
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func wavFile(s Sample) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	putU32(&b, uint32(36+len(s.PCM)))
	b.WriteString("WAVEfmt ")
	putU32(&b, 16)
	putU16(&b, 1) // PCM
	putU16(&b, 1) // mono
	putU32(&b, s.Rate)
	putU32(&b, s.Rate) // bytes per second, 8-bit mono
	putU16(&b, 1)
	putU16(&b, 8)
	b.WriteString("data")
	putU32(&b, uint32(len(s.PCM)))
	b.Write(s.PCM)
	if len(s.PCM)%2 == 1 {
		b.WriteByte(0x80)
	}
	return b.Bytes()
}
