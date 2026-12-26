package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

type Profile struct {
	ID      string `json:"id"`
	Library string `json:"library"`
	Exports string `json:"exports"`
	Server  string `json:"server"`
	Saved   bool   `json:"saved"`
	Default bool   `json:"auto"`
}

func (p *Profile) identify() error {
	var key string
	if p.Server != "" {
		u, err := serverURL(p.Server)
		if err != nil {
			return err
		}
		p.Server = u.String()
		p.Library, p.Exports = "", ""
		key = p.Server
	} else {
		if !filepath.IsAbs(p.Library) || p.Exports != "" && !filepath.IsAbs(p.Exports) {
			return errors.New("choose a media folder and an optional export folder")
		}
		p.Library = filepath.Clean(p.Library)
		if p.Exports != "" {
			p.Exports = filepath.Clean(p.Exports)
		}
		p.Saved = false
		key = p.Library
	}
	sum := sha256.Sum256([]byte(key))
	p.ID = hex.EncodeToString(sum[:16])
	return nil
}

func loadProfiles(dir string) ([]Profile, error) {
	data, err := os.ReadFile(filepath.Join(dir, "workspaces.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []Profile{}, nil
	}
	if err != nil {
		return nil, err
	}
	var records []Profile
	if err = json.Unmarshal(data, &records); err != nil {
		return nil, err
	}
	for i := range records {
		id := records[i].ID
		if records[i].identify() != nil || id != records[i].ID {
			return nil, errors.New("invalid workspace metadata")
		}
	}
	return records, nil
}

func legacyDestination(data string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(data, "legacy-destination.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	var folder string
	if err != nil || json.Unmarshal(raw, &folder) != nil || !filepath.IsAbs(folder) {
		return "", errors.New("cannot read previous export folder")
	}
	return folder, nil
}

func saveProfiles(dir string, profiles []Profile) error {
	return saveMetadata(dir, "workspaces", profiles)
}

func saveMetadata(dir, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, name+"-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name+".json"))
}

func without(profiles []Profile, id string) []Profile {
	return slices.DeleteFunc(slices.Clone(profiles), func(other Profile) bool { return other.ID == id })
}
