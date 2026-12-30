package launcher

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ParseICOFrame selects the embedded image frame from a Windows ICO blob whose dimension
// best matches targetSize (e.g. 16 for titlebar small icon, 48 for taskbar icon).
func ParseICOFrame(ico []byte, targetSize int) ([]byte, error) {
	if len(ico) < 6 {
		return nil, errors.New("ico header truncated")
	}
	reserved := binary.LittleEndian.Uint16(ico[0:2])
	iconType := binary.LittleEndian.Uint16(ico[2:4])
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	if reserved != 0 || iconType != 1 || count <= 0 {
		return nil, fmt.Errorf("invalid ico header (reserved=%d type=%d count=%d)", reserved, iconType, count)
	}
	if len(ico) < 6+count*16 {
		return nil, errors.New("ico directory truncated")
	}

	bestIdx := -1
	bestDiff := 1 << 30
	bestOffset := uint32(0)
	bestSize := uint32(0)

	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(ico[off])
		if w == 0 {
			w = 256
		}
		imgSize := binary.LittleEndian.Uint32(ico[off+8 : off+12])
		imgOffset := binary.LittleEndian.Uint32(ico[off+12 : off+16])
		if imgSize == 0 || uint64(imgOffset)+uint64(imgSize) > uint64(len(ico)) {
			continue
		}
		diff := w - targetSize
		if diff < 0 {
			diff = -diff
		}
		if bestIdx == -1 || diff < bestDiff {
			bestIdx = i
			bestDiff = diff
			bestOffset = imgOffset
			bestSize = imgSize
		}
	}

	if bestIdx == -1 {
		return nil, errors.New("no valid image frame found in ico")
	}
	return ico[bestOffset : bestOffset+bestSize], nil
}
