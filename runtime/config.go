package runtime

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/tethux/tethux/internal/runtimeid"
	"github.com/tethux/tethux/runtime/errs"
)

// Config contains validated endpoints and paths resolved from one instance's TOML file.
type Config struct {
	ID          string             `json:"id"`
	Listen      Address            `json:"listen"`
	Peers       map[string]Address `json:"peers"`
	Certificate string             `json:"certificate"`
	PrivateKey  string             `json:"private_key"`
	TrustedCA   string             `json:"trusted_ca"`
	StateDir    string             `json:"state_dir"`
}

type configDocument struct {
	ID     string            `toml:"id"`
	Listen string            `toml:"listen"`
	Peers  map[string]string `toml:"peers"`
}

// LoadConfig reads an instance config without opening listeners or identity files.
func LoadConfig(path string) (Config, error) {
	absolute, pathErr := filepath.Abs(path)
	if pathErr != nil {
		return Config{}, errs.Wrap("resolve config path", errs.ErrConfig, path, pathErr)
	}
	data, readErr := os.ReadFile(absolute) // #nosec G304 -- The CLI intentionally reads the operator-selected configuration.
	if readErr != nil {
		return Config{}, errs.Wrap("read config", errs.ErrConfig, absolute, readErr)
	}
	var document configDocument
	if decodeErr := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&document); decodeErr != nil {
		var missing *toml.StrictMissingError
		if errors.As(decodeErr, &missing) {
			keys := make([]string, 0, len(missing.Errors))
			for _, field := range missing.Errors {
				keys = append(keys, strings.Join(field.Key(), "."))
			}
			return Config{}, errs.Wrap("reject unknown config fields", errs.ErrConfig, absolute+" ["+strings.Join(keys, ", ")+"]", decodeErr)
		}
		return Config{}, errs.Wrap("decode config", errs.ErrConfig, absolute, decodeErr)
	}
	if !runtimeid.Valid(document.ID) {
		return Config{}, errs.New("validate config identity", errs.ErrConfig, document.ID)
	}
	dir := filepath.Dir(absolute)
	listen, listenErr := ParseAddress(document.Listen, dir)
	if listenErr != nil {
		return Config{}, errs.Wrap("validate listener", errs.ErrConfig, absolute, listenErr)
	}
	peers := make(map[string]Address, len(document.Peers))
	ids := make([]string, 0, len(document.Peers))
	for id := range document.Peers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !runtimeid.Valid(id) || id == document.ID {
			return Config{}, errs.New("validate peer identity", errs.ErrConfig, id)
		}
		peer, peerErr := ParseAddress(document.Peers[id], dir)
		if peerErr != nil {
			return Config{}, errs.Wrap("validate peer address", errs.ErrConfig, id, peerErr)
		}
		peers[id] = peer
	}
	return Config{
		ID: document.ID, Listen: listen, Peers: peers,
		Certificate: filepath.Join(dir, "identity.crt"),
		PrivateKey:  filepath.Join(dir, "identity.key"),
		TrustedCA:   filepath.Join(dir, "ca.crt"),
		StateDir:    filepath.Join(dir, "state"),
	}, nil
}
