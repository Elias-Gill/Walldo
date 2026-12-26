package wallpaper

import "fmt"

// Common interfaces and logic that remains equal on every engine implementation

type FillStyle int

const (
	FILL_ZOOM FillStyle = iota
	FILL_CENTER
	FILL_TILE
	FILL_ORIGINAL
	FILL_SCALE
)

func (m FillStyle) String() string {
	switch m {
	case FILL_ZOOM:
		return "FILL_ZOOM"
	case FILL_CENTER:
		return "FILL_CENTER"
	case FILL_TILE:
		return "FILL_TILE"
	case FILL_ORIGINAL:
		return "FILL_ORIGINAL"
	case FILL_SCALE:
		return "FILL_SCALE"
	default:
		return fmt.Sprintf("FillStyle(%d)", int(m))
	}
}
