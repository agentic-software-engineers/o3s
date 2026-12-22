package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// Settings hands back the settings file of the home the menu works on, and reports whether the home holds one yet.
func Settings() ([]byte, bool, error) {
	dir, err := workingHome()
	// Report a machine that keeps no home yet
	if errors.Is(err, errNoHomeYet) {
		return nil, false, nil
	}
	// Hand back a home that stays unknown
	if err != nil {
		return nil, false, err
	}
	data, err := os.ReadFile(filepath.Join(dir, config.File))
	// Report a home that holds no settings yet
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	return data, err == nil, err
}

// CheckSettings holds settings a page hands over to the rules a home's file follows, and names the first they break.
func CheckSettings(data []byte) error {
	_, err := config.Parse(data)
	return err
}

// SaveSettings writes settings a page hands over to the home the menu works on, in the shape o3s writes, and hands
// back the file as written.
func SaveSettings(data []byte) ([]byte, error) {
	c, err := config.Parse(data)
	// Turn away settings that break a rule of the file
	if err != nil {
		return nil, err
	}
	dir, err := workingHome()
	// Hand back a machine without a home to write to
	if err != nil {
		return nil, err
	}
	// Hand back settings that fail to write
	if err := c.Save(dir); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, config.File))
}
