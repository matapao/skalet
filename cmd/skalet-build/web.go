package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func buildWeb(variant string, check bool) error {
	bundler, err := browserCompiler()
	if err != nil {
		return err
	}
	variants := []string{"full", "first"}
	if variant != "" {
		variants = []string{variant}
	}
	root := "internal/webui/dist"
	if err := os.MkdirAll(root, 0750); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".skalet-web-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	for _, v := range variants {
		out := filepath.Join(tmp, v)
		pages := []string{"launcher"}
		if v == "full" {
			pages = append(pages, "door")
		}
		for _, page := range pages {
			dir := filepath.Join(out, page)
			assets := []string{"index.html"}
			entry := "main"
			if page == "launcher" {
				assets = append(assets, "manifest.webmanifest", "icon-192.png", "icon-512.png", "worker.js")
				entry = v
			}
			for _, a := range assets {
				if err := copyFile(filepath.Join("web", page, a), filepath.Join(dir, a), 0644); err != nil {
					return err
				}
			}
			if err := run(nil, bundler, "app=web/"+page+"/"+entry+".ts", "app.css-bundle=web/"+page+"/app.css", "--outdir="+dir, "--bundle", "--format=esm", "--target=es2022", "--platform=browser", "--legal-comments=none", "--log-level=warning"); err != nil {
				return err
			}
			if err := os.Rename(filepath.Join(dir, "app.css-bundle.css"), filepath.Join(dir, "app.css")); err != nil { // #nosec G703 -- fixed build members inside the private staging or validated release output directory.
				return err
			}
		}
		for _, module := range []string{"spaces", "net", "browser"} {
			entry := "web/" + module + "/index.ts"
			if err := run(nil, bundler, entry, "--outfile="+filepath.Join(out, module+".js"), "--bundle", "--format=esm", "--target=es2022", "--platform=browser", "--legal-comments=eof", "--log-level=warning"); err != nil {
				return err
			}
		}
	}
	for _, v := range variants {
		target, stage := filepath.Join(root, v), filepath.Join(tmp, v)
		if check {
			if err := sameTree(stage, target); err != nil {
				return fmt.Errorf("%s: %w", v, err)
			}
			continue
		}
		backup := filepath.Join(tmp, v+".previous")
		err := os.Rename(target, backup) // #nosec G703 -- fixed build members inside the private staging or validated release output directory.
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(stage, target); err != nil { // #nosec G703 -- fixed build members inside the private staging or validated release output directory.
			if _, e := os.Stat(backup); e == nil { // #nosec G703 -- fixed build members inside the private staging or validated release output directory.
				if e := os.Rename(backup, target); e != nil { // #nosec G703 -- fixed build members inside the private staging or validated release output directory.
					return errors.Join(err, e)
				}
			}
			return err
		}
	}
	return nil
}
func listing(dir string) ([]string, error) {
	var names []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasSuffix(path, ".gitkeep") {
			names = append(names, path)
		}
		return err
	})
	return names, err
}
func sameTree(a, b string) error {
	names, err := listing(a)
	if err != nil {
		return err
	}
	other, err := listing(b)
	if err != nil {
		return err
	}
	if !slices.Equal(names, other) {
		return errors.New("browser asset lists differ")
	}
	for _, p := range names {
		x, err := fs.ReadFile(os.DirFS(a), p) // #nosec G304 -- repository build input or privately staged output.
		if err != nil {
			return err
		}
		y, err := fs.ReadFile(os.DirFS(b), p) // #nosec G304 -- repository build input or privately staged output.
		if err != nil {
			return err
		}
		if !bytes.Equal(x, y) {
			return fmt.Errorf("embedded asset differs: %s", p)
		}
	}
	return nil
}
