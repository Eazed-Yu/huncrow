package keymap

import "slices"

// Conflicts returns groups sharing a chord and When condition. An unconditional
// binding belongs to every conflict group for its chord.
func (k *Keymap) Conflicts() [][]Binding {
	byChord := make(map[[2]Key][]compiledBinding)
	var chordOrder [][2]Key
	for _, entry := range k.bindings {
		var chord [2]Key
		copy(chord[:], entry.chord)
		if _, exists := byChord[chord]; !exists {
			chordOrder = append(chordOrder, chord)
		}
		byChord[chord] = append(byChord[chord], entry)
	}
	var conflicts [][]Binding
	for _, chord := range chordOrder {
		conflicts = append(conflicts, whenConflicts(byChord[chord])...)
	}
	return conflicts
}

func whenConflicts(entries []compiledBinding) [][]Binding {
	if len(entries) < 2 {
		return nil
	}
	byWhen := make(map[string][]int)
	var whenOrder []string
	for i, entry := range entries {
		if _, exists := byWhen[entry.when]; !exists && entry.when != "" {
			whenOrder = append(whenOrder, entry.when)
		}
		byWhen[entry.when] = append(byWhen[entry.when], i)
	}
	if len(whenOrder) == 0 {
		whenOrder = append(whenOrder, "")
	}
	var conflicts [][]Binding
	for _, when := range whenOrder {
		indices := byWhen[when]
		if when != "" && len(byWhen[""]) > 0 {
			indices = append(slices.Clone(indices), byWhen[""]...)
			slices.Sort(indices)
		}
		if len(indices) < 2 {
			continue
		}
		group := make([]Binding, 0, len(indices))
		for _, i := range indices {
			group = append(group, entries[i].binding)
		}
		conflicts = append(conflicts, group)
	}
	return conflicts
}
