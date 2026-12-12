package main

// WriteRoster puts every character's standing pose side by side, in its own
// colours, which is how character numbers were matched to names.
func WriteRoster(path, game string) error {
	var row []*Composite
	var boxes [][]Box
	for _, no := range AllCharacters(game) {
		ch, err := LoadCharacter(game, no)
		if err != nil {
			return err
		}
		ram, err := ch.PlayerPalette(0)
		if err != nil {
			return err
		}
		c := &Composite{}
		for _, f := range ch.Ply.Anims[0].Frames {
			if c, err = Compose(f, ch.Tables, ch.Game1, ch.Sprites, ram); err != nil {
				return err
			}
			if c.Img.Bounds().Dx() > 1 {
				break
			}
		}
		row = append(row, c)
		boxes = append(boxes, nil)
	}
	return WritePreview(path, [][]*Composite{row}, [][][]Box{boxes}, 1)
}
