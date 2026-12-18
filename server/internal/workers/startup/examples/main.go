// Command examples writes the examples of the files that start a
// transcoding worker, from the server's own templates, into the folder it
// is given: make worker-examples writes deploy/workers.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"watchmymedia/server/internal/workers/startup"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: examples <folder>")
		os.Exit(2)
	}
	dir := os.Args[1]
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: examples in the repository, for everyone to read
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, e := range startup.Examples() {
		text, err := startup.ExampleText(e)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, e.Name), []byte(text), 0o644) //nolint:gosec // G306: examples in the repository, for everyone to read
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, e.Name+":", err)
			os.Exit(1)
		}
	}
}
