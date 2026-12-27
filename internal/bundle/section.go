package bundle

import (
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// Limits of a bundle section (contract extension-api, section BundleSection).
const (
	// MaxSectionFileSize is the largest file of a section in bytes (256 KiB).
	MaxSectionFileSize = 256 * 1024
	// MaxSectionFiles is the largest number of files that one layer passes.
	MaxSectionFiles = 200
)

// SectionFile is one file of a section folder.
//
// @created-by T031
type SectionFile struct {
	// Layer is `bundle` or `pack:<id>`.
	Layer Layer
	// Order is the position of the layer: the packs in bundle.yaml order, then the bundle.
	Order int
	// Path is the path inside the bundle root, with slashes.
	Path string
	// Data is the file content, at most MaxSectionFileSize bytes.
	Data []byte
}

// ReadSection reads the files of the folder `folder` in each layer: the enabled packs in
// bundle.yaml order (low), then the bundle itself (high). It does not parse the files.
//
// A file above 256 KiB is not read. A layer passes its first 200 files in name order; each
// later file is not read. Both give one Problem (a warning) with the path in File and a fixed
// message that holds no file content. A nested folder gives a warning problem and is ignored.
// A link and a file that is not a plain file are ignored. A missing folder gives nothing.
//
// @created-by T031
// @spec FR-019
func ReadSection(root, folder string) ([]SectionFile, []Problem) {
	if root == "" || folder == "" {
		return nil, nil
	}
	packs, _ := readPacks(root)
	var files []SectionFile
	var problems []Problem
	for i, p := range packs {
		f, pr := readSectionLayer(root, packsDir+"/"+p.ID+"/", folder, Layer("pack:"+p.ID), i)
		files = append(files, f...)
		problems = append(problems, pr...)
	}
	f, pr := readSectionLayer(root, "", folder, LayerBundle, len(packs))
	return append(files, f...), append(problems, pr...)
}

// LayerOfPath returns the layer of a path inside the bundle root: `pack:<id>` for a path under
// packs/<id>/, else `bundle`.
//
// @created-by T031
func LayerOfPath(p string) Layer {
	rest, ok := strings.CutPrefix(p, packsDir+"/")
	if !ok {
		return LayerBundle
	}
	id, _, found := strings.Cut(rest, "/")
	if !found || id == "" {
		return LayerBundle
	}
	return Layer("pack:" + id)
}

// readSectionLayer reads one folder of one layer. The prefix is the layer folder inside the
// root: empty for the bundle itself.
func readSectionLayer(root, prefix, folder string, layer Layer, order int) ([]SectionFile, []Problem) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil
	}
	defer func() { _ = r.Close() }()
	dir := prefix + folder
	entries, err := fs.ReadDir(r.FS(), dir)
	if err != nil {
		return nil, nil
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })

	var files []SectionFile
	var problems []Problem
	problem := func(file, msg string, warning bool) {
		problems = append(problems, Problem{File: file, Line: 1, Column: 1, Message: msg, Warning: warning})
	}
	seen := 0
	for _, e := range entries {
		file := dir + "/" + e.Name()
		switch {
		case e.IsDir():
			problem(file, "nested folder is ignored", true)
			continue
		case !e.Type().IsRegular():
			continue
		}
		seen++
		if seen > MaxSectionFiles {
			problem(file, "file is not passed: a layer passes at most 200 files", true)
			continue
		}
		data, tooLarge := readSectionFile(r, file)
		if tooLarge {
			problem(file, "file is not passed: it is larger than 256 KiB", true)
			continue
		}
		if data == nil {
			continue // unreadable: skipped; the poll tries again
		}
		files = append(files, SectionFile{Layer: layer, Order: order, Path: file, Data: data})
	}
	return files, problems
}

// readSectionFile reads a file of the root. It reports tooLarge for a file above the limit, also
// when the size changes during the read. A read error gives nil data and false.
func readSectionFile(r *os.Root, name string) (data []byte, tooLarge bool) {
	f, err := r.Open(name)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || info.Size() > MaxSectionFileSize {
		return nil, err == nil
	}
	data, err = io.ReadAll(io.LimitReader(f, MaxSectionFileSize+1))
	if err != nil {
		return nil, false
	}
	if len(data) > MaxSectionFileSize {
		return nil, true
	}
	if data == nil {
		data = []byte{}
	}
	return data, false
}

// coreFolders are the bundle folders that the core reads itself. The folder "workflows" is not
// one of them: the module "workflows" reads it (T052).
var coreFolders = []string{profilesDir, cardTypesDir, packsDir}

// CoreFolders returns the names of the bundle folders that the core reads itself. A module
// section must not use one of them. The start checks and UnknownFolders both use this list, so
// there is one source of truth.
//
// @created-by T031
// @spec FR-018
func CoreFolders() []string { return slices.Clone(coreFolders) }

// UnknownFolders returns the sorted names of the folders in the bundle root that the core does
// not read and that no module registered (`known`). The core reports them as a count; they are
// not an error. A folder with a name that starts with a dot (like .git) is not listed. A missing
// root gives nothing.
//
// @created-by T031
// @modified-by T032
// @spec FR-019
func UnknownFolders(root string, known []string) []string {
	if root == "" {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || slices.Contains(known, name) || slices.Contains(coreFolders, name) {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
