package runtime

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tethux/tethux/runtime/errs"
)

// Address is a parsed endpoint suitable for net.Listen or net.Dialer.
type Address struct {
	Network string `json:"network"`
	Address string `json:"address"`
}

// ParseAddress infers TCP from host:port and Unix from paths, relative to dir.
func ParseAddress(value, dir string) (Address, error) {
	network, address := "", value
	switch {
	case strings.HasPrefix(value, "unix:"):
		network, address = "unix", strings.TrimPrefix(value, "unix:")
	case strings.HasPrefix(value, "tcp:"):
		network, address = "tcp", strings.TrimPrefix(value, "tcp:")
	case strings.Contains(value, "/") || !strings.Contains(value, ":"):
		network = "unix"
	default:
		network = "tcp"
	}
	if address == "" || strings.TrimSpace(address) != address || strings.ContainsRune(address, '\x00') {
		return Address{}, errs.New("parse address", errs.ErrAddress, value)
	}
	if network == "unix" {
		if !filepath.IsAbs(address) {
			address = filepath.Join(dir, address)
		}
		return Address{Network: network, Address: filepath.Clean(address)}, nil
	}
	_, port, splitErr := net.SplitHostPort(address)
	if splitErr != nil {
		return Address{}, errs.Wrap("parse TCP address", errs.ErrAddress, value, splitErr)
	}
	number, portErr := strconv.ParseUint(port, 10, 16)
	if portErr != nil || number == 0 {
		return Address{}, errs.Wrap("parse TCP port (1-65535)", errs.ErrAddress, value, portErr)
	}
	return Address{Network: network, Address: address}, nil
}
