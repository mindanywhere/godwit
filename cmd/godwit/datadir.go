package main

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
)

// productionDataDir is Godwit's data directory: the system's per-user config
// directory joined with "Godwit", except on Windows, where it is .godwit-var-long
// in the home directory: an MSIX redirects what it creates under %APPDATA% into
// its private store, where the CLI and the Local API socket cannot reach it.
// Var-Long keeps its own directory, apart from any official Godwit install.
// It needs neither a running App nor a display.
func productionDataDir() (string, error) {
	mygo.App.SetName("Godwit Var-Long")
	if runtime.GOOS == "windows" {
		home, err := os.UserHomeDir()
		return filepath.Join(home, ".godwit-var-long"), err
	}
	return mygo.App.Path(mygo.PathUserData)
}

func defaultDataDir() (string, error) {
	dir, err := productionDataDir()
	if mygo.IsDev() {
		dir += "-dev"
	}
	return dir, err
}

// singleInstance: a GUI on dir takes mygo's single-instance lock, which is
// per user, not per directory. Only the production directory does; a GUI on
// another one runs beside it, guarded by that directory's owner lock.
func singleInstance(dir string) bool {
	def, err := productionDataDir()
	return err == nil && filepath.Clean(def) == filepath.Clean(dir)
}
