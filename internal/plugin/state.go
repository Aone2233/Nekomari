package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	logger "github.com/Aone2233/nekomari/utils/log"
)

// State persists the enabled flag, what was approved and the last error for
// each installed plugin in DataDir/state.json. Keeping it
// next to the plugin directories keeps plugin management self-contained.
type State struct {
	mu      sync.Mutex
	path    string
	current map[string]PluginState // nil until the file was read
}

// PluginState is the persisted state of one plugin.
type PluginState struct {
	Enabled                 bool      `json:"enabled"`
	ApprovedPermissionsHash string    `json:"approved_permissions_hash"`
	Pages                   string    `json:"pages,omitempty"` // whether its pages were approved, see pagesUnapproved
	LastError               string    `json:"last_error"`
	UpdatedAt               time.Time `json:"updated_at"`
}

type stateDocument struct {
	Plugins map[string]PluginState `json:"plugins"`
}

func openState(path string) *State {
	return &State{path: path}
}

// load reads the file unless that already happened. While it fails, get reports
// every plugin as disabled and set refuses to write.
func (s *State) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensure()
}

func (s *State) get(short string) PluginState {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.ensure()
	return s.current[short]
}

// anyEnabled reports whether short names an enabled plugin, ignoring case: on a
// case-insensitive filesystem "Demo" and "demo" are the same directory, so a
// package spelled differently still replaces the enabled plugin's files. It fails
// closed: with an unreadable state file nobody knows, so the answer is yes.
func (s *State) anyEnabled(short string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ensure() != nil {
		return true
	}
	for name, st := range s.current {
		if st.Enabled && strings.EqualFold(name, short) {
			return true
		}
	}
	return false
}

// set records the state of one plugin. When saving fails the new state still applies
// until the panel stops, because that is what the plugin is actually doing.
func (s *State) set(short string, st PluginState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensure(); err != nil {
		return err
	}
	st.UpdatedAt = time.Now().UTC()
	s.current[short] = st
	return s.save()
}

func (s *State) delete(short string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensure(); err != nil {
		return err
	}
	if _, ok := s.current[short]; !ok {
		return nil
	}
	delete(s.current, short)
	return s.save()
}

// ensure reads the file on first use. A file that cannot be read is an error every
// time, so a passing I/O problem never ends in saving an empty set over it. One that
// cannot be parsed is moved aside: it holds the approvals and which plugins were on.
func (s *State) ensure() error {
	if s.current != nil {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.current = map[string]PluginState{}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read plugin state: %w", err)
	}
	var document stateDocument
	if err := json.Unmarshal(data, &document); err != nil {
		damaged := s.path + ".damaged-" + time.Now().UTC().Format("20060102T150405.000000000")
		if renameErr := os.Rename(s.path, damaged); renameErr != nil {
			return fmt.Errorf("plugin state is damaged and cannot be moved aside: %w", errors.Join(err, renameErr))
		}
		logger.Errorf("plugin", "plugin state is damaged, so every plugin starts disabled; the file was kept as %s: %v", damaged, err)
		document.Plugins = nil // may hold the part before the damage
	}
	if document.Plugins == nil {
		document.Plugins = map[string]PluginState{}
	}
	s.current = document.Plugins
	return nil
}

// save replaces the file in one step, so a full disk or a crash leaves the previous
// version instead of half of the new one.
func (s *State) save() error {
	data, err := json.MarshalIndent(stateDocument{Plugins: s.current}, "", "  ")
	if err != nil {
		return fmt.Errorf("save plugin state: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), "."+stateFileName+"-")
	if err != nil {
		return fmt.Errorf("save plugin state: %w", err)
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	err = errors.Join(err, file.Chmod(0644), file.Sync(), file.Close())
	if err == nil {
		err = os.Rename(file.Name(), s.path)
	}
	if err != nil {
		return fmt.Errorf("save plugin state: %w", err)
	}
	return nil
}
