package components

import (
	"image"
	"log"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
	"github.com/elias-gill/walldo-in-go/config"
	"github.com/elias-gill/walldo-in-go/wallpaper"
)

// wallpaperCell is a minimal tappable image used instead of a button and stack.
type wallpaperCell struct {
	widget.BaseWidget
	path string
	img  *canvas.Image
}

func newWallpaperCell(path string) *wallpaperCell {
	cell := &wallpaperCell{
		path: path,
		img:  canvas.NewImageFromImage(nil),
	}
	cell.img.ScaleMode = canvas.ImageScaleFastest
	cell.img.FillMode = canvas.ImageFillContain
	cell.ExtendBaseWidget(cell)
	return cell
}

func (c *wallpaperCell) setImage(img image.Image) {
	c.img.Image = img
	c.img.Refresh()
}

func (c *wallpaperCell) Tapped(*fyne.PointEvent) {
	if err := wallpaper.SetWallpaper(c.path, config.Config.WallpfillMode); err != nil {
		log.Println("Error setting wallpaper:", err)
	}
}

func (c *wallpaperCell) CreateRenderer() fyne.WidgetRenderer {
	return &wallpaperCellRenderer{img: c.img}
}

type wallpaperCellRenderer struct {
	img *canvas.Image
}

func (r *wallpaperCellRenderer) Layout(size fyne.Size) {
	r.img.Resize(size)
	r.img.Move(fyne.NewPos(0, 0))
}

func (r *wallpaperCellRenderer) MinSize() fyne.Size {
	return fyne.NewSize(0, 0)
}

func (r *wallpaperCellRenderer) Refresh() {
	r.img.Refresh()
}

func (r *wallpaperCellRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.img}
}

func (r *wallpaperCellRenderer) Destroy() {}
