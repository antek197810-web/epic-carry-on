// Epic Carry On carries installed Epic Games Launcher games between two computers on USB drives.
package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"os"

	"epiccarryon/internal/app"
)

//go:embed ui
var uiFiles embed.FS

// Version is replaced at build time.
var Version = "dev"

func main() {
	browser := flag.Bool("browser", false, "open the interface in a browser instead of a window")
	ver := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *ver {
		fmt.Println("Epic Carry On", Version)
		return
	}
	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		panic(err)
	}
	if err := run(app.New(ui, Version), *browser); err != nil {
		showError(err)
		os.Exit(1)
	}
}
