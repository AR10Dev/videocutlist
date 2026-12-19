package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"

	"github.com/zalando/go-keyring"
)

const keyringService = "VideoCutList"

type Bridge struct {
	root        string
	choose      func(string) (string, error)
	save        func(string) (string, error)
	mu          sync.Mutex
	active      *session
	directories map[string]bool
	transfers   map[string]context.CancelFunc
}

func New(root string, choose, save func(string) (string, error)) *Bridge {
	return &Bridge{root: root, choose: choose, save: save, directories: make(map[string]bool), transfers: make(map[string]context.CancelFunc)}
}

func (b *Bridge) ChooseDirectory(exports bool) (string, error) {
	title := "Choose media library"
	if exports {
		title = "Choose export folder"
	}
	dir, err := b.choose(title)
	if err != nil || dir == "" {
		return "", err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.directories[dir] = true
	return dir, nil
}

func (b *Bridge) Profiles() ([]Profile, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return loadProfiles(b.root)
}

func removeSecret(id string) error {
	if err := keyring.Delete(keyringService, id); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return errors.New("unlock the system keyring to remove the saved token")
	}
	return nil
}

func (b *Bridge) Forget(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	profiles, err := loadProfiles(b.root)
	if err != nil {
		return err
	}
	for _, p := range profiles {
		if p.ID == id && p.Saved {
			if err := removeSecret(id); err != nil {
				return err
			}
		}
	}
	return saveProfiles(b.root, without(profiles, id))
}

func (b *Bridge) prepareLocal(p Profile, previous Profile, data string) error {
	if (!b.directories[p.Library] && previous.Library != p.Library) ||
		(!b.directories[p.Exports] && previous.Exports != p.Exports) {
		return errors.New("choose both folders using the folder picker")
	}
	if err := checkDirectories(p); err != nil {
		return err
	}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			return errors.New("install FFmpeg and FFprobe to edit on this device")
		}
	}
	return os.MkdirAll(data, 0700)
}

func (b *Bridge) Connect(p Profile, token string) (Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active != nil {
		return Session{}, errors.New("close the current workspace before connecting")
	}
	if err := p.identify(); err != nil {
		return Session{}, err
	}
	profiles, err := loadProfiles(b.root)
	if err != nil {
		return Session{}, err
	}
	i := slices.IndexFunc(profiles, func(other Profile) bool { return other.ID == p.ID })
	var previous Profile
	if i >= 0 {
		previous = profiles[i]
	}
	data := filepath.Join(b.root, p.ID)
	provided := token != ""
	if p.Server == "" {
		if err := b.prepareLocal(p, previous, data); err != nil {
			return Session{}, err
		}
	} else if p.Saved && token == "" {
		if !previous.Saved {
			return Session{}, errors.New("enter a token to save it")
		}
		token, err = keyring.Get(keyringService, p.ID)
		if err != nil {
			return Session{}, errors.New("unlock the system keyring or enter a new token")
		}
	}
	s, err := start(p, data, token)
	if err != nil {
		return Session{}, err
	}
	defer func() {
		if b.active == nil {
			_ = s.stop()
		}
	}()
	if p.Saved && provided {
		if err := keyring.Set(keyringService, p.ID, token); err != nil {
			return Session{}, errors.New("system keyring unavailable. Unlock it or connect without remembering the token")
		}
	} else if !p.Saved && previous.Saved {
		if err := removeSecret(p.ID); err != nil {
			return Session{}, err
		}
	}
	records := without(profiles, p.ID)
	if p.Default {
		for i := range records {
			records[i].Default = false
		}
	}
	if err := saveProfiles(b.root, append([]Profile{p}, records...)); err != nil {
		return Session{}, err
	}
	b.active = s
	return s.Session, nil
}

func (b *Bridge) Disconnect() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active == nil {
		return nil
	}
	for _, cancel := range b.transfers {
		cancel()
	}
	s := b.active
	b.active = nil
	return s.stop()
}
