//go:build !windows

package app

import (
	"os"
	"strconv"
	"time"
)

func keepAwake() {}

var mbps, _ = strconv.Atoi(os.Getenv("EPICCARRYON_MBPS"))

// slow imitates a USB stick when the interface is previewed without one.
func slow(n int64) {
	if mbps > 0 {
		time.Sleep(time.Duration(n) * time.Second / time.Duration(mbps<<20))
	}
}
