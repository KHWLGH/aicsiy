package resources

import (
	"bytes"
	"encoding/binary"
)

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

type groupIconEntry struct {
	Width      int
	Height     int
	BytesInRes uint32
	ID         uint16
}

// parseGroupIconEntries parses a Windows PE RT_GROUP_ICON (GRPICONDIR + 14-byte GRPICONDIRENTRY)
// resource payload and returns entries sorted from highest resolution/size to lowest.
func parseGroupIconEntries(raw []byte) []groupIconEntry {
	if len(raw) < 6 {
		return nil
	}
	resType := binary.LittleEndian.Uint16(raw[2:4])
	count := int(binary.LittleEndian.Uint16(raw[4:6]))
	if resType != 1 || count <= 0 {
		return nil
	}
	maxEntries := (len(raw) - 6) / 14
	if count > maxEntries {
		count = maxEntries
	}
	if count == 0 {
		return nil
	}

	entries := make([]groupIconEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 6 + i*14
		w := int(raw[off+0])
		if w == 0 {
			w = 256
		}
		h := int(raw[off+1])
		if h == 0 {
			h = 256
		}
		entries = append(entries, groupIconEntry{
			Width:      w,
			Height:     h,
			BytesInRes: binary.LittleEndian.Uint32(raw[off+8 : off+12]),
			ID:         binary.LittleEndian.Uint16(raw[off+12 : off+14]),
		})
	}

	// Insertion sort descending by area, then BytesInRes, then ID (<= ~10 icon sizes).
	for i := 1; i < len(entries); i++ {
		cur := entries[i]
		j := i - 1
		for j >= 0 && groupIconEntryBetter(cur, entries[j]) {
			entries[j+1] = entries[j]
			j--
		}
		entries[j+1] = cur
	}
	return entries
}

func groupIconEntryBetter(a, b groupIconEntry) bool {
	areaA := a.Width * a.Height
	areaB := b.Width * b.Height
	if areaA != areaB {
		return areaA > areaB
	}
	if a.BytesInRes != b.BytesInRes {
		return a.BytesInRes > b.BytesInRes
	}
	return a.ID > b.ID
}

// pickBestPNGIcon selects the highest-resolution PNG RT_ICON payload from a parsed RT_GROUP_ICON.
func pickBestPNGIcon(groupRaw []byte, loadIcon func(id uint16) []byte) []byte {
	for _, entry := range parseGroupIconEntries(groupRaw) {
		if entry.ID == 0 {
			continue
		}
		data := loadIcon(entry.ID)
		if len(data) >= len(pngMagic) && bytes.Equal(data[:len(pngMagic)], pngMagic) {
			return data
		}
	}
	return nil
}
