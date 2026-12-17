package netmenu

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"bngpilot/pc-helper/internal/lobby"
)

type Place struct {
	Server string `json:"server"`
	Room   string `json:"room"`
}
type Places struct {
	Favorites []Place `json:"favorites"`
	Recent    []Place `json:"recent"`
}

func readPlaces(path string) Places {
	var p Places
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 32768 || json.Unmarshal(b, &p) != nil || len(p.Recent) > 6 || len(p.Favorites) > 32 {
		return Places{}
	}
	return p
}
func (m *Menu) savePlaces(p Places) error {
	path := m.placesPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "rooms-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := errors.Join(json.NewEncoder(f).Encode(p), f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	m.state.Places = p
	return nil
}
func (m *Menu) remember(v lobby.Snapshot) {
	p := m.state.Places
	r := Place{v.Server, v.RoomName}
	if len(p.Recent) > 0 && p.Recent[0] == r {
		return
	}
	p.Recent = append([]Place{r}, slices.DeleteFunc(slices.Clone(p.Recent), func(old Place) bool { return old == r })...)
	p.Recent = p.Recent[:min(6, len(p.Recent))]
	if err := m.savePlaces(p); err != nil {
		m.state.Error = "Die letzten Räume konnten nicht gespeichert werden."
	}
}
func (m *Menu) favorite(server, room string) error {
	p := m.state.Places
	r := Place{server, room}
	if i := slices.Index(p.Favorites, r); i >= 0 {
		p.Favorites = slices.Delete(slices.Clone(p.Favorites), i, i+1)
	} else {
		v := m.lobby.Snapshot()
		if !v.Connected || v.RoomID == 0 || v.RoomName != room || v.Server != server {
			return lobby.ErrStale
		}
		if len(p.Favorites) >= 32 {
			return errors.New("Entferne zuerst einen der 32 Favoriten.")
		}
		p.Favorites = append(slices.Clone(p.Favorites), r)
	}
	if err := m.savePlaces(p); err != nil {
		return errors.New("Der Favorit konnte nicht gespeichert werden.")
	}
	return nil
}
