// Package assets embeds the prebuilt CSS, JS and icons. Consumers never need
// Node, a CSS toolchain or network access at runtime.
package assets

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sync"
)

//go:embed dist
var embedded embed.FS

var (
	versionOnce sync.Once
	version     string
)

// FS returns the embedded asset tree rooted at dist.
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic("assets: " + err.Error())
	}
	return sub
}

// Version returns a short content hash used for cache-busting asset URLs.
func Version() string {
	versionOnce.Do(func() {
		h := sha256.New()
		root := FS()
		_ = fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, err := fs.ReadFile(root, path)
			if err != nil {
				return nil
			}
			h.Write([]byte(path))
			h.Write(b)
			return nil
		})
		version = hex.EncodeToString(h.Sum(nil))[:12]
	})
	return version
}
