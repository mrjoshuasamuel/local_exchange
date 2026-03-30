package notify

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Event represents a file system change.
type Event struct {
	Type string `json:"type"` // "create", "modify", "delete", "rename"
	Path string `json:"path"` // relative path from root
}

// Watcher monitors a directory for changes and emits debounced events.
type Watcher struct {
	root     string
	fsw      *fsnotify.Watcher
	logger   *slog.Logger
	eventsCh chan Event
	done     chan struct{}

	mu       sync.Mutex
	pending  map[string]Event
	timer    *time.Timer
}

const debounceInterval = 200 * time.Millisecond

func NewWatcher(root string, logger *slog.Logger) (*Watcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	w := &Watcher{
		root:     filepath.Clean(root),
		fsw:      fsw,
		logger:   logger,
		eventsCh: make(chan Event, 100),
		done:     make(chan struct{}),
		pending:  make(map[string]Event),
	}

	// Add root and all subdirectories
	if err := w.addRecursive(root); err != nil {
		fsw.Close()
		return nil, err
	}

	go w.loop()

	return w, nil
}

// Events returns the channel of debounced file change events.
func (w *Watcher) Events() <-chan Event {
	return w.eventsCh
}

// Close stops the watcher.
func (w *Watcher) Close() error {
	close(w.done)
	return w.fsw.Close()
}

func (w *Watcher) addRecursive(root string) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // skip inaccessible paths
		}
		if info.IsDir() {
			if watchErr := w.fsw.Add(path); watchErr != nil {
				w.logger.Warn("failed to watch directory", "path", path, "error", watchErr)
			}
		}
		return nil
	})
}

func (w *Watcher) loop() {
	for {
		select {
		case <-w.done:
			return
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			w.handleFSEvent(ev)
		case err, ok := <-w.fsw.Errors:
			if !ok {
				return
			}
			w.logger.Error("watcher error", "error", err)
		}
	}
}

func (w *Watcher) handleFSEvent(ev fsnotify.Event) {
	rel, err := filepath.Rel(w.root, ev.Name)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)

	var eventType string
	switch {
	case ev.Op&fsnotify.Create != 0:
		eventType = "create"
		// Watch new directories
		if info, err := filepath.Abs(ev.Name); err == nil {
			_ = info
			_ = w.fsw.Add(ev.Name)
		}
	case ev.Op&fsnotify.Write != 0:
		eventType = "modify"
	case ev.Op&fsnotify.Remove != 0:
		eventType = "delete"
	case ev.Op&fsnotify.Rename != 0:
		eventType = "rename"
	default:
		return
	}

	event := Event{Type: eventType, Path: rel}

	w.mu.Lock()
	w.pending[rel] = event
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(debounceInterval, w.flush)
	w.mu.Unlock()
}

func (w *Watcher) flush() {
	w.mu.Lock()
	events := make([]Event, 0, len(w.pending))
	for _, ev := range w.pending {
		events = append(events, ev)
	}
	w.pending = make(map[string]Event)
	w.mu.Unlock()

	for _, ev := range events {
		select {
		case w.eventsCh <- ev:
		default:
			w.logger.Warn("event channel full, dropping event", "path", ev.Path)
		}
	}
}
