package components

import (
	"context"
	"log"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/cognusion/imaging"
	"github.com/elias-gill/walldo-in-go/config"
	"github.com/elias-gill/walldo-in-go/fuzzy_engine/matching"
	"github.com/elias-gill/walldo-in-go/images"
	"github.com/elias-gill/walldo-in-go/wallpaper"
)

type wallpaperCard struct {
	image       images.Image
	container   *fyne.Container
	applyButton *widget.Button
	img         *canvas.Image
	loaded      bool
	loading     bool
	token       int
}

type thumbJob struct {
	card  *wallpaperCard
	image images.Image
	token int
}

type thumbResult struct {
	card  *wallpaperCard
	token int
	img   *canvas.Image
}

const thumbBatchSize = 3

type WallpaperGallery struct {
	rootContainer *fyne.Container
	gridLayout    *fyne.Container
	cards         map[string]*wallpaperCard
	allImages     []images.Image
	allPaths      []string // Cached paths to avoid allocations on every keystroke

	debounceTimer *time.Timer
	cancelWorkers context.CancelFunc // Cancels previous rendering routines
	renderSeq     int
	mu            sync.Mutex
}

func NewGallery() *WallpaperGallery {
	grid := container.NewWithoutLayout()
	rootContainer := container.New(
		layout.NewPaddedLayout(),
		container.NewScroll(grid),
	)

	return &WallpaperGallery{
		gridLayout:    grid,
		rootContainer: rootContainer,
		cards:         make(map[string]*wallpaperCard),
	}
}

func (w *WallpaperGallery) View() *fyne.Container {
	return w.rootContainer
}

func (w *WallpaperGallery) RefreshGallery() {
	w.mu.Lock()
	w.allImages = images.ListImages()

	// Cache paths immediately to optimize subsequent fuzzy search iterations
	w.allPaths = make([]string, len(w.allImages))
	for i, img := range w.allImages {
		w.allPaths[i] = img.Path
	}
	w.mu.Unlock()

	w.RenderGrid(w.allImages)
}

func (w *WallpaperGallery) FilterGallery(query string) {
	w.mu.Lock()
	if w.debounceTimer != nil {
		w.debounceTimer.Stop()
	}

	w.debounceTimer = time.AfterFunc(110*time.Millisecond, func() {
		if query == "" {
			w.RenderGrid(w.allImages)
			return
		}

		w.mu.Lock()
		cachedPaths := w.allPaths
		cachedImages := w.allImages
		w.mu.Unlock()

		var filtered []images.Image
		matches := matching.FindAll(query, cachedPaths)
		for _, match := range matches {
			filtered = append(filtered, cachedImages[match.Idx])
		}

		w.RenderGrid(filtered)
	})
	w.mu.Unlock()
}

func (w *WallpaperGallery) RenderGrid(targetImages []images.Image) {
	w.mu.Lock()
	// Stop any active thumbnail workers from processing obsolete image batches
	if w.cancelWorkers != nil {
		w.cancelWorkers()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelWorkers = cancel
	w.renderSeq++
	seq := w.renderSeq

	// Prepare data state off the main UI thread
	targetCards := make([]*wallpaperCard, len(targetImages))
	jobs := make([]thumbJob, 0, len(targetImages))
	for i, img := range targetImages {
		card, exists := w.cards[img.Path]
		if !exists {
			pathCopy := img.Path
			button := widget.NewButton("", func() {
				err := wallpaper.SetWallpaper(pathCopy, config.Config.WallpfillMode)
				if err != nil {
					log.Println("Error setting wallpaper:", err)
				}
			})
			card = &wallpaperCard{
				image:       img,
				container:   container.NewStack(button),
				applyButton: button,
			}
			w.cards[img.Path] = card
		} else if card.image.Thumbnail != img.Thumbnail {
			card.image = img
			card.loaded = false
		}

		targetCards[i] = card
		if !card.loaded {
			card.token++
			card.loading = true
			jobs = append(jobs, thumbJob{card: card, image: card.image, token: card.token})
		}
	}
	w.mu.Unlock()

	// Safely perform structural mutations inside the main GUI thread loop
	fyne.DoAndWait(func() {
		w.mu.Lock()
		stale := seq != w.renderSeq
		w.mu.Unlock()
		if stale {
			return
		}

		w.gridLayout.RemoveAll()
		for _, card := range targetCards {
			w.gridLayout.Add(card.container)
		}
		w.gridLayout.Layout = layout.NewGridWrapLayout(fyne.NewSize(gridScale()))
		w.gridLayout.Refresh()
	})

	if len(jobs) > 0 {
		go w.fillContainers(ctx, jobs)
	}
}

func (w *WallpaperGallery) fillContainers(ctx context.Context, jobs []thumbJob) {
	workers := runtime.NumCPU() / 2
	if workers <= 0 {
		workers = 1
	}

	queue := make(chan thumbJob, len(jobs))
	results := make(chan thumbResult, len(jobs))
	var wg sync.WaitGroup
	var collectorWg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range queue {
				select {
				case <-ctx.Done():
					return
				default:
				}

				if err := job.image.GenerateThumbnail(); err != nil {
					w.failThumb(job)
					continue
				}

				// Decode off the UI thread so the card only receives a ready image.
				decoded, err := imaging.Open(job.image.Thumbnail)
				if err != nil {
					w.failThumb(job)
					continue
				}

				img := canvas.NewImageFromImage(decoded)
				img.ScaleMode = canvas.ImageScaleFastest
				img.FillMode = canvas.ImageFillContain

				select {
				case <-ctx.Done():
					return
				case results <- thumbResult{card: job.card, token: job.token, img: img}:
				}
			}
		}()
	}

	collectorWg.Add(1)
	go func() {
		defer collectorWg.Done()
		batch := make([]thumbResult, 0, thumbBatchSize)
		for res := range results {
			batch = append(batch, res)
			if len(batch) >= thumbBatchSize {
				w.applyThumbBatch(batch)
				batch = make([]thumbResult, 0, thumbBatchSize)
			}
		}
		if len(batch) > 0 {
			w.applyThumbBatch(batch)
		}
	}()

producer:
	for _, job := range jobs {
		select {
		case <-ctx.Done():
			break producer
		case queue <- job:
		}
	}
	close(queue)
	wg.Wait()
	close(results)
	collectorWg.Wait()
	debug.FreeOSMemory()
}

func (w *WallpaperGallery) failThumb(job thumbJob) {
	w.mu.Lock()
	if job.card.token == job.token {
		job.card.loading = false
	}
	w.mu.Unlock()
}

func (w *WallpaperGallery) applyThumbBatch(batch []thumbResult) {
	items := append([]thumbResult(nil), batch...)
	fyne.Do(func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, res := range items {
			if res.card.token != res.token {
				continue
			}
			if res.card.img != nil {
				res.card.container.Remove(res.card.img)
				res.card.img = nil
			}
			res.card.img = res.img
			res.card.loaded = true
			res.card.loading = false
			res.card.container.Add(res.img)
			res.card.container.Refresh()
		}
	})
}

func gridScale() (float32, float32) {
	switch config.Config.GridSize {
	case config.LARGE:
		return 145, 128
	case config.SMALL:
		return 90, 80
	default:
		return 115, 105
	}
}
