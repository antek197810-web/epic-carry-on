//go:build !windows

package main

import (
	"fmt"
	"os"

	"epiccarryon/internal/app"
)

// On other systems the program only serves the interface, for development.
func run(a *app.App, _ bool) error {
	url, err := a.Listen()
	if err != nil {
		return err
	}
	fmt.Println(url)
	select {}
}

func showError(err error) { fmt.Fprintln(os.Stderr, err) }
