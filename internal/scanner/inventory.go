package scanner

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type inventoryEntry struct {
	File
	Fingerprint string
}

func readSidecar(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit+1))
}

type inventory struct {
	Files       []File
	Entries     map[string]inventoryEntry
	Directories []string
	Protected   []string
	Warnings    []Warning
	Unavailable bool
}

func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func protectedRoots(paths []string) []string {
	var roots []string
	for _, path := range paths {
		if path == "" {
			continue
		}
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
		roots = append(roots, path)
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != path {
			roots = append(roots, resolved)
		}
	}
	return roots
}

// Inventory reads only supported sidecars and never follows a directory twice
// along the same branch. It is shared by the development scanreport tool.
func Inventory(ctx context.Context, root string) ([]File, []Warning, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	inv := walkInventory(ctx, root, nil, false, nil)
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if inv.Unavailable {
		return nil, inv.Warnings, fmt.Errorf("root unavailable: %s", root)
	}
	return inv.Files, inv.Warnings, nil
}
func walkInventory(ctx context.Context, root string, old map[string]inventoryEntry, full bool, protected []string) inventory {
	return walkInventoryInner(ctx, root, old, full, protected, true)
}

func walkInventoryInner(ctx context.Context, root string, old map[string]inventoryEntry, full bool, protected []string, mount bool) inventory {
	protected = protectedRoots(protected)
	result := inventory{Entries: map[string]inventoryEntry{}, Warnings: []Warning{}}
	rootEntries, err := os.ReadDir(root)
	if err != nil {
		result.Unavailable = true
		result.Warnings = append(result.Warnings, Warning{"folder_unavailable", root})
		return result
	}
	if mount && len(rootEntries) == 0 && len(old) > 0 {
		result.Unavailable = true
		result.Warnings = append(result.Warnings, Warning{"folder_unavailable", root})
		return result
	}
	branch := map[string]bool{}
	var walk func(string, int)
	walk = func(dir string, depth int) {
		if ctx.Err() != nil {
			return
		}
		if depth > 12 {
			result.Warnings = append(result.Warnings, Warning{"depth_limit", dir})
			result.Protected = append(result.Protected, dir)
			return
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			result.Warnings = append(result.Warnings, Warning{"folder_unreadable", dir})
			result.Protected = append(result.Protected, dir)
			return
		}
		for _, p := range protected {
			if inside(p, real) || inside(p, dir) {
				result.Warnings = append(result.Warnings, Warning{"generated_directory", dir})
				return
			}
		}
		if branch[real] {
			result.Warnings = append(result.Warnings, Warning{"symlink_loop", dir})
			return
		}
		branch[real] = true
		defer delete(branch, real)
		entries, err := os.ReadDir(dir)
		if err != nil {
			result.Warnings = append(result.Warnings, Warning{"folder_unreadable", dir})
			result.Protected = append(result.Protected, dir)
			return
		}
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), ".ignore") || strings.EqualFold(entry.Name(), ".nomedia") {
				return
			}
		}
		result.Directories = append(result.Directories, dir)
		for _, entry := range entries {
			if ctx.Err() != nil {
				return
			}
			name := entry.Name()
			path := filepath.Join(dir, name)
			if strings.HasPrefix(name, ".") {
				continue
			}
			info, err := os.Stat(path)
			if err != nil {
				result.Warnings = append(result.Warnings, Warning{"file_unreadable", path})
				result.Protected = append(result.Protected, path)
				continue
			}
			if info.IsDir() {
				if strings.EqualFold(name, "BDMV") || strings.EqualFold(name, "VIDEO_TS") {
					result.Warnings = append(result.Warnings, Warning{"unsupported_disc", path})
					continue
				}
				if !IgnoreDirectory(name) {
					walk(path, depth+1)
				}
				continue
			}
			if !info.Mode().IsRegular() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(name))
			if ext == ".iso" || ext == ".sup" || ext == ".idx" || ext == ".sub" {
				result.Warnings = append(result.Warnings, Warning{"unsupported_format", path})
				continue
			}
			if IgnoreFile(name, info.Size()) {
				continue
			}
			if !IsVideo(path) && !IsSubtitle(path) && !IsImage(path) && ext != ".nfo" {
				continue
			}
			previous, ok := old[path]
			record := inventoryEntry{File: File{Path: path, Size: info.Size(), Mtime: info.ModTime().UnixNano()}}
			if ok && !full && record.Size == previous.Size && record.Mtime == previous.Mtime && !(ext == ".nfo" && len(previous.Data) > maxNFOBytes) {
				record = previous
			} else {
				if ext == ".strm" || ext == ".nfo" {
					limit := int64(maxNFOBytes)
					if ext == ".strm" {
						limit = 16 << 10
					}
					if info.Size() <= limit {
						record.Data, err = readSidecar(path, limit)
						if err != nil {
							result.Warnings = append(result.Warnings, Warning{"file_unreadable", path})
							result.Protected = append(result.Protected, path)
							continue
						}
					}
					if info.Size() > limit || int64(len(record.Data)) > limit {
						result.Warnings = append(result.Warnings, Warning{"sidecar_too_large", path})
						record.Data = []byte{}
					}
				}
				if IsVideo(path) {
					record.Fingerprint, err = fingerprint(path, record.Data, ext == ".strm")
					if err != nil {
						result.Warnings = append(result.Warnings, Warning{"file_unreadable", path})
						result.Protected = append(result.Protected, path)
						continue
					}
				}
				// Never cache a partial copy; the debounced write event will retry it.
				current, err := os.Stat(path)
				if err != nil || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
					result.Warnings = append(result.Warnings, Warning{"file_changing", path})
					result.Protected = append(result.Protected, path)
					continue
				}
			}
			result.Entries[path] = record
			result.Files = append(result.Files, record.File)
		}
	}
	walk(root, 0)
	// Inaccessible subtrees remain represented, preventing disappearance or a
	// single permission failure from reassigning their movie grouping.
	for path, entry := range old {
		for _, prefix := range result.Protected {
			if inside(prefix, path) {
				if _, ok := result.Entries[path]; !ok {
					result.Entries[path] = entry
					result.Files = append(result.Files, entry.File)
				}
				break
			}
		}
	}
	addNFOImages(&result)
	return result
}

func scopedInventory(ctx context.Context, root string, old map[string]inventoryEntry, full bool, protected, scopes []string) inventory {
	if full || len(scopes) == 0 || len(old) == 0 {
		return walkInventory(ctx, root, old, full, protected)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) == 0 {
		return inventory{Unavailable: true, Warnings: []Warning{{"folder_unavailable", root}}}
	}
	result := inventory{Entries: map[string]inventoryEntry{}, Warnings: []Warning{}}
	for path, entry := range old {
		result.Entries[path] = entry
	}
	var targets []string
	for _, scope := range scopes {
		if inside(root, scope) {
			targets = append(targets, scope)
		}
	}
	sort.Strings(targets)
	var selected []string
	for _, target := range targets {
		redundant := false
		for _, parent := range selected {
			if inside(parent, target) {
				redundant = true
				break
			}
		}
		if !redundant {
			selected = append(selected, target)
		}
	}
	for _, target := range selected {
		if target == root {
			return walkInventory(ctx, root, old, false, protected)
		}
		cache := map[string]inventoryEntry{}
		for path, entry := range old {
			if inside(target, path) {
				cache[path] = entry
				delete(result.Entries, path)
			}
		}
		if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
			continue
		}
		part := walkInventoryInner(ctx, target, cache, false, protected, false)
		if part.Unavailable {
			result.Protected = append(result.Protected, target)
			for path, entry := range cache {
				result.Entries[path] = entry
			}
		} else {
			for path, entry := range part.Entries {
				result.Entries[path] = entry
			}
		}
		result.Warnings = append(result.Warnings, part.Warnings...)
		result.Protected = append(result.Protected, part.Protected...)
	}
	for _, entry := range result.Entries {
		result.Files = append(result.Files, entry.File)
	}
	addNFOImages(&result)
	return result
}

func addNFOImages(result *inventory) {
	// NFO may explicitly reference existing artwork outside its media root.
	// These server-known files are only artwork candidates, never video entries.
	files := append([]File{}, result.Files...)
	for _, file := range files {
		if !strings.EqualFold(filepath.Ext(file.Path), ".nfo") {
			continue
		}
		for _, path := range NFOImagePaths(file.Data, file.Path) {
			if _, ok := result.Entries[path]; ok {
				continue
			}
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			entry := inventoryEntry{File: File{Path: path, Size: info.Size(), Mtime: info.ModTime().UnixNano()}}
			result.Entries[path] = entry
			result.Files = append(result.Files, entry.File)
		}
	}
}
func fingerprint(path string, data []byte, strm bool) (string, error) {
	if strm {
		return fmt.Sprintf("%x", sha1.Sum(data)), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	hash := sha1.New()
	if _, err = io.CopyN(hash, f, min(info.Size(), 64<<10)); err != nil {
		return "", err
	}
	if info.Size() > 64<<10 {
		if _, err = f.Seek(info.Size()-(64<<10), io.SeekStart); err != nil {
			return "", err
		}
		if _, err = io.Copy(hash, f); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%d:%x", info.Size(), hash.Sum(nil)), nil
}
func (e *Engine) loadInventory(ctx context.Context, id int64, root string) (map[string]inventoryEntry, error) {
	rows, err := e.database.Read.QueryContext(ctx, "SELECT path,size,mtime_ns,fingerprint,data FROM scan_inventory WHERE library_id=? AND root=?", id, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]inventoryEntry{}
	for rows.Next() {
		var record inventoryEntry
		if err = rows.Scan(&record.Path, &record.Size, &record.Mtime, &record.Fingerprint, &record.Data); err != nil {
			return nil, err
		}
		out[record.Path] = record
	}
	return out, rows.Err()
}
func (e *Engine) persistInventory(ctx context.Context, id int64, root string, inv inventory, previous map[string]inventoryEntry) error {
	if inv.Unavailable {
		return nil
	}
	var changes []string
	for path, entry := range inv.Entries {
		if old, ok := previous[path]; !ok || entry.Size != old.Size || entry.Mtime != old.Mtime || entry.Fingerprint != old.Fingerprint || !bytes.Equal(entry.Data, old.Data) {
			changes = append(changes, path)
		}
	}
	for path := range previous {
		if _, present := inv.Entries[path]; !present {
			changes = append(changes, path)
		}
	}
	for len(changes) > 0 {
		if err := e.waitForSpace(ctx, id); err != nil {
			return err
		}
		err := func() error {
			tx, err := e.database.Write.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()
			began := time.Now()
			for count := 0; len(changes) > 0 && count < 200; count++ {
				path := changes[0]
				changes = changes[1:]
				if entry, present := inv.Entries[path]; present {
					_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO scan_inventory(library_id,root,path,size,mtime_ns,fingerprint,data) VALUES(?,?,?,?,?,?,?)", id, root, path, entry.Size, entry.Mtime, entry.Fingerprint, entry.Data)
				} else {
					_, err = tx.ExecContext(ctx, "DELETE FROM scan_inventory WHERE library_id=? AND root=? AND path=?", id, root, path)
				}
				if err != nil {
					return err
				}
				if time.Since(began) >= 2*time.Second {
					break
				}
			}
			return tx.Commit()
		}()
		if err != nil {
			return err
		}
	}
	return nil
}
