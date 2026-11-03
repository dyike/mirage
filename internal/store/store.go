package store

import (
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/tunnel"
)

// store keeps the saved connections in connections.json under the user's
// config directory (the app's sandbox on iOS), and a small JPEG of each
// connection's last picture beside it.
type Store struct {
	mu      sync.Mutex
	dir     string
	conns   []connection.Profile
	thumb   map[string]image.Image // decoded thumbnails, by connection ID
	prefs   Preferences
	tunnels []tunnel.Config // without their keys; see tunnels.go
}

type Preferences struct {
	KeyboardLayers        map[string][]string `json:"keyboard_layers,omitempty"`
	KeyboardLayoutVersion int                 `json:"keyboard_layout_version,omitempty"`
	KeyboardCustom        bool                `json:"keyboard_custom,omitempty"`
	KeyboardKeys          []string            `json:"keyboard_keys,omitempty"`
	TerminalFontSize      int                 `json:"terminal_font_size,omitempty"`
	TerminalTheme         string              `json:"terminal_theme,omitempty"`
	View                  string              `json:"view"`
	Quality               string              `json:"quality"`
	VideoPreset           string              `json:"video_preset,omitempty"`
	Clipboard             bool                `json:"clipboard"`
	SidebarCollapsed      bool                `json:"sidebar_collapsed,omitempty"`
	KeyBarPinned          bool                `json:"key_bar_pinned,omitempty"`
	// DefaultTunnel is the WireGuard configuration connections use unless
	// they choose otherwise; empty for none.
	DefaultTunnel string `json:"default_tunnel,omitempty"`
}

func Open() *Store {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return OpenAt(filepath.Join(dir, "Mirage"))
}

func OpenAt(dir string) *Store {
	s := &Store{dir: dir, thumb: map[string]image.Image{}, prefs: Preferences{View: "grid", Quality: connection.QualityAuto, Clipboard: true}}
	if b, err := os.ReadFile(filepath.Join(s.dir, "connections.json")); err == nil {
		json.Unmarshal(b, &s.conns)
	}
	if data, err := os.ReadFile(filepath.Join(s.dir, "preferences.json")); err == nil {
		json.Unmarshal(data, &s.prefs)
	}
	if data, err := os.ReadFile(filepath.Join(s.dir, "tunnels.json")); err == nil {
		json.Unmarshal(data, &s.tunnels)
	}
	return s
}

func (s *Store) Directory() string { return s.dir }

func (s *Store) Preferences() Preferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefs := s.prefs
	prefs.KeyboardKeys = slices.Clone(prefs.KeyboardKeys)
	prefs.KeyboardLayers = cloneKeyboardLayers(prefs.KeyboardLayers)
	return prefs
}

func (s *Store) SetPreferences(prefs Preferences) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "preferences.json")
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	prefs.KeyboardKeys = slices.Clone(prefs.KeyboardKeys)
	prefs.KeyboardLayers = cloneKeyboardLayers(prefs.KeyboardLayers)
	s.prefs = prefs
	return nil
}

// List returns the connections, most recently used first.
func (s *Store) List() []connection.Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.conns)
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastUsed.After(out[j].LastUsed) })
	return out
}

// Get returns the connection with id.
func (s *Store) Get(id string) (connection.Profile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		if c.ID == id {
			return c, true
		}
	}
	return connection.Profile{}, false
}

// Put adds or replaces a connection, giving a new one an ID.
func (s *Store) Put(c connection.Profile) (connection.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.ID == "" {
		c.ID = connection.NewID()
	}
	previous := s.conns
	s.conns = slices.Clone(s.conns)
	if i := slices.IndexFunc(s.conns, func(o connection.Profile) bool { return o.ID == c.ID }); i >= 0 {
		s.conns[i] = c
	} else {
		s.conns = append(s.conns, c)
	}
	if err := s.saveLocked(); err != nil {
		s.conns = previous
		return connection.Profile{}, err
	}
	return c, nil
}

// Delete removes a connection and its thumbnail.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.conns
	s.conns = slices.DeleteFunc(slices.Clone(s.conns), func(c connection.Profile) bool { return c.ID == id })
	if err := s.saveLocked(); err != nil {
		s.conns = previous
		return err
	}
	delete(s.thumb, id)
	os.Remove(s.thumbPath(id))
	return nil
}

// Touch marks a connection as just used.
func (s *Store) Touch(id string) {
	if c, ok := s.Get(id); ok {
		c.LastUsed = time.Now()
		s.Put(c)
	}
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.conns, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "connections.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, "connections.json"))
}

func (s *Store) thumbPath(id string) string { return filepath.Join(s.dir, "thumb-"+id+".jpg") }

// Thumbnail returns the connection's last picture, if one was saved.
func (s *Store) Thumbnail(id string) image.Image {
	s.mu.Lock()
	defer s.mu.Unlock()
	if img, ok := s.thumb[id]; ok {
		return img
	}
	var img image.Image
	if f, err := os.Open(s.thumbPath(id)); err == nil {
		img, _ = jpeg.Decode(f)
		f.Close()
	}
	s.thumb[id] = img
	return img
}

// SaveThumbnail scales src down to a card-sized JPEG.
func (s *Store) SaveThumbnail(id string, src image.Image) {
	b := src.Bounds()
	if b.Empty() {
		return
	}
	const w = 480
	h := max(1, w*b.Dy()/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Rect, src, b, draw.Src, nil)
	os.MkdirAll(s.dir, 0o700)
	f, err := os.Create(s.thumbPath(id))
	if err != nil {
		return
	}
	jpeg.Encode(f, dst, &jpeg.Options{Quality: 80})
	f.Close()
	s.mu.Lock()
	s.thumb[id] = dst
	s.mu.Unlock()
}

func cloneKeyboardLayers(layers map[string][]string) map[string][]string {
	if layers == nil {
		return nil
	}
	out := make(map[string][]string, len(layers))
	for id, keys := range layers {
		out[id] = slices.Clone(keys)
	}
	return out
}
