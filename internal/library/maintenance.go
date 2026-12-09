package library

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
)

// Purged 是一次清理的结果。
type Purged struct {
	// Items 与 Files 是从数据库里清掉的条目数与文件记录数。
	Items int
	Files int
	// Artifacts 是数据目录里删掉的、已经没有对应条目的生成物（文件夹）数。
	Artifacts int
}

// FolderRef 是一个分类的一个文件夹。
type FolderRef struct {
	LibraryID int64
	Path      string
}

// PurgeMissing 清除在 before 之前就已经消失的文件与条目（连同它们的进度与收藏），
// 并删除数据目录 metadata/ 下已经没有对应条目的生成物。
//
// 只删数据库记录与数据目录里的生成物，不碰媒体文件夹。
func (s *Service) PurgeMissing(ctx context.Context, before time.Time) (Purged, error) {
	var purged Purged
	tx, err := s.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return purged, err
	}
	defer tx.Rollback()
	edge := before.UTC().Unix()

	// 条目用过的图片：条目清掉后，由它们缩放出来的缓存图片也一并作废。
	artSources := map[string]bool{}
	rows, err := tx.QueryContext(ctx, "SELECT poster,backdrop,thumb,logo FROM items WHERE missing_since IS NOT NULL AND missing_since<?", edge)
	if err != nil {
		return purged, err
	}
	for rows.Next() {
		var poster, backdrop, thumb, logo sql.NullString
		if err = rows.Scan(&poster, &backdrop, &thumb, &logo); err != nil {
			break
		}
		for _, source := range []sql.NullString{poster, backdrop, thumb, logo} {
			if source.Valid && source.String != "" {
				artSources[source.String] = true
			}
		}
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return purged, err
	}

	// 先清条目：它的季、分集、文件记录、进度、收藏随外键一起清掉。
	result, err := tx.ExecContext(ctx, "DELETE FROM items WHERE missing_since IS NOT NULL AND missing_since<?", edge)
	if err != nil {
		return purged, err
	}
	removed, _ := result.RowsAffected()
	purged.Items = int(removed)
	// 再清条目还在、但自己已经消失的文件记录（多版本里少掉的那个版本）。
	result, err = tx.ExecContext(ctx, "DELETE FROM media_files WHERE missing_since IS NOT NULL AND missing_since<?", edge)
	if err != nil {
		return purged, err
	}
	removed, _ = result.RowsAffected()
	purged.Files = int(removed)

	// 生成物的清理放在同一个写事务里：事务没结束前不会有新条目占用刚腾出来的编号，
	// 不会把新条目的图片当成没人要的删掉。
	for _, group := range []struct{ dir, query string }{{"items", "SELECT id FROM items"}, {"subtitles", "SELECT id FROM media_files"}} {
		count, err := s.removeOrphans(ctx, tx, group.dir, group.query)
		purged.Artifacts += count
		if err != nil {
			return purged, err
		}
	}
	if s.InvalidateImage != nil {
		for source := range artSources {
			if err = s.InvalidateImage(ctx, source); err != nil {
				return purged, err
			}
		}
	}
	return purged, tx.Commit()
}

// removeOrphans 删除 root 下名字是编号、而数据库里已经没有这个编号的文件夹。
// 名字不是编号的东西不是本程序生成的，一律不动。
func (s *Service) removeOrphans(ctx context.Context, tx *db.WriteTx, group, idQuery string) (int, error) {
	root, err := s.generatedDir(group)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return 0, err
	}
	if len(entries) == 0 {
		return 0, nil
	}
	alive := map[int64]bool{}
	rows, err := tx.QueryContext(ctx, idQuery)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			break
		}
		alive[id] = true
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		if err = ctx.Err(); err != nil {
			return count, err
		}
		if !entry.IsDir() {
			continue
		}
		id, parseErr := strconv.ParseInt(entry.Name(), 10, 64)
		if parseErr != nil || id < 1 || itoa(id) != entry.Name() || alive[id] {
			continue
		}
		if err = root.RemoveAll(entry.Name()); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// UnreadableFolders 返回此刻读不到的分类文件夹（不存在、不是文件夹、没有权限或挂载掉线）。
func (s *Service) UnreadableFolders(ctx context.Context) ([]FolderRef, error) {
	rows, err := s.Database.Read.QueryContext(ctx, "SELECT library_id,path FROM library_folders ORDER BY library_id,id")
	if err != nil {
		return nil, err
	}
	var folders []FolderRef
	for rows.Next() {
		var folder FolderRef
		if err = rows.Scan(&folder.LibraryID, &folder.Path); err != nil {
			break
		}
		folders = append(folders, folder)
	}
	_ = rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return nil, err
	}
	var unreadable []FolderRef
	for _, folder := range folders {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if !folderReadable(folder.Path) {
			unreadable = append(unreadable, folder)
		}
	}
	return unreadable, nil
}

// folderReadable 只做读取：打开文件夹并试着读一项。
func folderReadable(path string) bool {
	dir, err := os.Open(path)
	if err != nil {
		return false
	}
	defer dir.Close()
	if info, err := dir.Stat(); err != nil || !info.IsDir() {
		return false
	}
	_, err = dir.ReadDir(1)
	return err == nil || errors.Is(err, io.EOF)
}
