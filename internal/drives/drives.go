// Package drives lists the storage volumes that can carry a package.
package drives

// Drive is one mounted volume.
type Drive struct {
	Path     string `json:"path"`  // root, e.g. "E:\"
	Label    string `json:"label"` // volume label, may be empty
	FS       string `json:"fs"`    // "NTFS", "exFAT", "FAT32", ...
	Serial   string `json:"serial"`
	Total    int64  `json:"total"`
	Free     int64  `json:"free"`
	External bool   `json:"external"` // USB stick, USB disk, SD card
	System   bool   `json:"system"`   // holds Windows
}

// ID identifies the volume even when another stick gets the same drive letter.
func (d Drive) ID() string { return d.Path + "|" + d.Serial }
