package scanner

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
)

type storedFile struct {
	ID, ItemID, ParentID, SeriesID int64
	Path, Fingerprint, Type        string
	Size, Mtime                    int64
	Missing                        bool
}
type storedItem struct {
	ID                                         int64
	Type, Path, Signature, ArtSignature, Thumb string
	AddedAt                                    int64
	Missing                                    bool
}

func identity(kind, path string) string { return kind + "\x00" + path }
func jsonText(value any) string         { raw, _ := json.Marshal(value); return string(raw) }
func optionalString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
func optionalNumber(value int) any {
	if value == 0 {
		return nil
	}
	return value
}

func computeSortTitle(title, explicit string) string {
	if explicit != "" {
		return explicit
	}
	s := strings.ToLower(title)
	for _, article := range []string{"the ", "an ", "a "} {
		if trimmed, ok := strings.CutPrefix(s, article); ok {
			return trimmed
		}
	}
	return s
}

func idPlaceholders(ids []int64) (string, []any) {
	marks := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		marks[i], args[i] = "?", id
	}
	return strings.Join(marks, ","), args
}

func insertGenres(ctx context.Context, tx scanTx, itemID int64, genres []string) error {
	for position, genre := range genres {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO genres(name) VALUES(?)", genre); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO item_genres(item_id,genre_id,position) SELECT ?,id,? FROM genres WHERE name=?", itemID, position, genre); err != nil {
			return err
		}
	}
	return nil
}
func (e *Engine) oldRecords(ctx context.Context, id int64) ([]storedFile, map[string]storedItem, error) {
	rows, err := e.database.Read.QueryContext(ctx, `SELECT f.id,f.item_id,coalesce(i.parent_id,0),coalesce(i.series_id,0),f.path,f.fingerprint,i.type,f.size,f.mtime_ns,f.missing_since IS NOT NULL FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.library_id=? ORDER BY f.id`, id)
	if err != nil {
		return nil, nil, err
	}
	files := []storedFile{}
	for rows.Next() {
		var f storedFile
		if err = rows.Scan(&f.ID, &f.ItemID, &f.ParentID, &f.SeriesID, &f.Path, &f.Fingerprint, &f.Type, &f.Size, &f.Mtime, &f.Missing); err != nil {
			break
		}
		files = append(files, f)
	}
	_ = rows.Close()
	if err != nil {
		return nil, nil, err
	}
	rows, err = e.database.Read.QueryContext(ctx, "SELECT id,type,path,scan_signature,art_signature,coalesce(thumb,''),added_at,missing_since IS NOT NULL FROM items WHERE library_id=?", id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	items := map[string]storedItem{}
	for rows.Next() {
		var item storedItem
		if err = rows.Scan(&item.ID, &item.Type, &item.Path, &item.Signature, &item.ArtSignature, &item.Thumb, &item.AddedAt, &item.Missing); err != nil {
			return nil, nil, err
		}
		items[identity(item.Type, item.Path)] = item
	}
	return files, items, rows.Err()
}

// Scan synchronously runs one category. The scheduler calls the same path as
// tests and development tools, so mount protection is never bypassed.
func (e *Engine) Scan(ctx context.Context, id int64, full bool) (report Report, err error) {
	return e.scan(ctx, id, full, nil)
}

func (e *Engine) scan(ctx context.Context, id int64, full bool, scopes []string) (report Report, err error) {
	e.workMu.Lock()
	defer e.workMu.Unlock()
	start := time.Now()
	report.Warnings = []Warning{}
	var kind string
	var localMeta bool
	if err = e.database.Read.QueryRowContext(ctx, "SELECT kind,local_meta FROM libraries WHERE id=?", id).Scan(&kind, &localMeta); err != nil {
		return report, err
	}
	if _, err = e.database.Write.ExecContext(ctx, "UPDATE libraries SET scan_state='scanning' WHERE id=?", id); err != nil {
		return report, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _ = e.database.Write.ExecContext(cleanup, "UPDATE libraries SET scan_state='idle' WHERE id=?", id)
		e.phase(id, "idle", 0, 0)
	}()
	if err = e.waitForSpace(ctx, id); err != nil {
		return report, err
	}
	chosen, err := e.scrapers(ctx, id)
	if err != nil {
		return report, err
	}
	if full {
		// 完全重新读取：这个分类排着队或正在进行的刮削先停下，记住的识别结果和选用插件缓存着的
		// 查询结果一并作废。读完本地文件后清掉插件此前提供的资料，再按选用的插件从头刮削。
		defer e.endRescrape(id)
		if err = e.beginRescrape(ctx, id); err != nil {
			return report, err
		}
		e.forgetAnalysis(id)
		if err = e.options.Plugins.ClearCache(ctx, chosen.all()); err != nil {
			return report, err
		}
	}
	override := e.analyzer(ctx, id, chosen.analyzers)
	oldFiles, oldItems, err := e.oldRecords(ctx, id)
	if err != nil {
		return report, err
	}
	roots, err := e.libraryFolders(ctx, id)
	if err != nil {
		return report, err
	}
	inventories := map[string]inventory{}
	previousInventory := map[string]map[string]inventoryEntry{}
	allEntries := map[string]inventoryEntry{}
	items := []Item{}
	protected := []string{}
	protectedBase := append([]string{e.database.DataDir}, e.options.ProtectedDirs...)
	for _, root := range roots {
		e.phase(id, "traverse", len(inventories), len(roots))
		cache, loadErr := e.loadInventory(ctx, id, root)
		if loadErr != nil {
			return report, loadErr
		}
		previousInventory[root] = cache
		// An old schema may have records but no inventory yet.
		inv := scopedInventory(ctx, root, cache, full, protectedBase, scopes)
		if !inv.Unavailable && len(inv.Entries) == 0 {
			entries, readErr := os.ReadDir(root)
			if readErr != nil || len(entries) == 0 {
				for _, old := range oldFiles {
					if inside(root, old.Path) {
						inv.Unavailable = true
						inv.Warnings = append(inv.Warnings, Warning{"folder_unavailable", root})
						break
					}
				}
			}
		}
		report.Warnings = append(report.Warnings, inv.Warnings...)
		inventories[root] = inv
		if inv.Unavailable {
			protected = append(protected, root)
			continue
		}
		protected = append(protected, inv.Protected...)
		for path, entry := range inv.Entries {
			allEntries[path] = entry
		}
		recognized := RecognizeWith(root, kind, inv.Files, localMeta, override)
		items = append(items, recognized.Items...)
		report.Warnings = append(report.Warnings, recognized.Warnings...)
	}
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	// Match within this category, consuming each old file once. Identical copies
	// that are still present cannot be mistaken for moves.
	present := map[string]bool{}
	for _, item := range items {
		for _, v := range item.Versions {
			present[v.Path] = true
		}
	}
	byPath := make(map[string]storedFile, len(oldFiles))
	byFP := map[string][]storedFile{}
	for _, old := range oldFiles {
		byPath[old.Path] = old
		if !present[old.Path] && !insideAny(protected, old.Path) {
			byFP[old.Fingerprint] = append(byFP[old.Fingerprint], old)
		}
	}
	matched := map[string]storedFile{}
	usedFiles := map[int64]bool{}
	for _, item := range items {
		for _, v := range item.Versions {
			if old, ok := byPath[v.Path]; ok {
				matched[v.Path] = old
				usedFiles[old.ID] = true
			}
		}
	}
	for _, item := range items {
		for _, v := range item.Versions {
			if _, ok := matched[v.Path]; ok {
				continue
			}
			for _, old := range byFP[allEntries[v.Path].Fingerprint] {
				if !usedFiles[old.ID] && old.Type == item.Type {
					matched[v.Path] = old
					usedFiles[old.ID] = true
					break
				}
			}
		}
	}
	desired := map[string]int64{}
	claimed := map[int64]bool{}
	for _, item := range items {
		key := identity(item.Type, item.Path)
		if old, ok := oldItems[key]; ok {
			desired[key] = old.ID
			claimed[old.ID] = true
		}
	}
	for _, item := range items {
		key := identity(item.Type, item.Path)
		if desired[key] != 0 {
			continue
		}
		for _, v := range item.Versions {
			if old, ok := matched[v.Path]; ok && !claimed[old.ItemID] {
				desired[key] = old.ItemID
				claimed[old.ItemID] = true
				break
			}
		}
	}
	// Parent identities move with their matched descendants (including favorites
	// on a renamed series), while existing destination parents take precedence.
	for _, item := range items {
		for _, v := range item.Versions {
			old, ok := matched[v.Path]
			if !ok {
				continue
			}
			for _, candidate := range []struct {
				key string
				id  int64
			}{{identity("season", item.ParentPath), old.ParentID}, {identity("series", item.SeriesPath), old.SeriesID}} {
				if candidate.id != 0 && desired[candidate.key] == 0 && !claimed[candidate.id] {
					desired[candidate.key] = candidate.id
					claimed[candidate.id] = true
				}
			}
		}
	}
	oldByID := make(map[int64]storedItem, len(oldItems))
	for _, old := range oldItems {
		oldByID[old.ID] = old
	}
	seenIDs := map[int64]bool{}
	seenFiles := map[int64]bool{}
	newCount, newTitle := 0, ""
	addedIDs := []int64{}
	now := time.Now().UTC().Unix()
	for batchStart := 0; batchStart < len(items); {
		if err = e.waitForSpace(ctx, id); err != nil {
			return report, err
		}
		batch := items[batchStart:min(len(items), batchStart+200)]
		tx, beginErr := e.database.Write.BeginTx(ctx, nil)
		if beginErr != nil {
			return report, beginErr
		}
		writeErr := func() error {
			defer tx.Rollback()
			began := time.Now()
			for index, item := range batch {
				if index > 0 && time.Since(began) >= 2*time.Second {
					break
				}
				e.phase(id, "persist", batchStart, len(items))
				batchStart++
				key := identity(item.Type, item.Path)
				itemID := desired[key]
				old := oldByID[itemID]
				artSignature := ""
				for _, path := range []string{item.Poster, item.Backdrop, item.Thumb} {
					if path != "" {
						artSignature += fmt.Sprintf("%s:%d;", path, allEntries[path].Mtime)
					}
				}
				signature := fmt.Sprintf("%x", sha256.Sum256([]byte(jsonText(item)+artSignature)))
				addedAt := now
				if itemID != 0 {
					addedAt = old.AddedAt
				} else if item.Metadata.AddedAt > 0 && item.Metadata.AddedAt < now {
					addedAt = item.Metadata.AddedAt
				} else {
					for _, v := range item.Versions {
						if mtime := v.Mtime / int64(time.Second); mtime < addedAt {
							addedAt = mtime
						}
					}
				}
				restoreItem := len(item.Versions) == 0
				for _, v := range item.Versions {
					if !v.IsStrm || v.TargetKind != "local" {
						restoreItem = true
						break
					}
				}
				if itemID == 0 || old.Signature != signature || full {
					source := item.Metadata.Source
					if source == "" {
						source = "filename"
					}
					parentID := desired[identity("season", item.ParentPath)]
					if item.Type == "season" {
						parentID = desired[identity("series", item.ParentPath)]
					}
					seriesID := desired[identity("series", item.SeriesPath)]
					var seasonNumber any
					if item.Type == "season" || item.Type == "episode" {
						seasonNumber = item.SeasonNumber
					}
					values := []any{id, nullableID(parentID), nullableID(seriesID), item.Type, item.Path, item.Title, computeSortTitle(item.Title, item.Metadata.SortTitle), optionalString(item.Metadata.OriginalTitle), optionalNumber(item.Year), optionalString(item.Metadata.Premiered), optionalString(item.Metadata.Overview), optionalString(item.Metadata.Tagline), nullableRating(item.Metadata.Rating), optionalString(item.Metadata.ContentRating), nullableID(item.Metadata.RuntimeMs), seasonNumber, optionalNumber(item.EpisodeNumber), optionalNumber(item.EpisodeEnd), optionalString(item.Metadata.Status), jsonText(item.Metadata.Studios), jsonText(item.Metadata.Countries), optionalString(item.Metadata.Collection), jsonText(item.Metadata.ExternalIDs), optionalString(item.Poster), optionalString(item.Backdrop), optionalString(item.Thumb), source, addedAt, now, signature, artSignature}
					if itemID == 0 {
						result, err := tx.ExecContext(ctx, `INSERT INTO items(library_id,parent_id,series_id,type,path,title,sort_title,original_title,year,premiered,overview,tagline,rating,content_rating,runtime_ms,season_number,episode_number,episode_end,status,studios,countries,collection,external_ids,poster,backdrop,thumb,meta_source,added_at,updated_at,scan_signature,art_signature) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, values...)
						if err != nil {
							return err
						}
						itemID, err = result.LastInsertId()
						if err != nil {
							return err
						}
						desired[key] = itemID
						report.Added++
						addedIDs = append(addedIDs, itemID)
						if item.Type == "movie" || item.Type == "episode" || item.Type == "video" {
							newCount++
							newTitle = item.Title
						}
					} else {
						if _, err := tx.ExecContext(ctx, `UPDATE items SET library_id=?,parent_id=?,series_id=?,type=?,path=?,title=?,sort_title=?,original_title=?,year=?,premiered=?,overview=?,tagline=?,rating=?,content_rating=?,runtime_ms=?,season_number=?,episode_number=?,episode_end=?,status=?,studios=?,countries=?,collection=?,external_ids=?,poster=?,backdrop=?,thumb=?,meta_source=?,added_at=?,updated_at=?,scan_signature=?,art_signature=? WHERE id=? AND meta_locked=0`, append(values, itemID)...); err != nil {
							return err
						}
						report.Updated++
					}
				}
				if old.Missing && restoreItem {
					if _, err := tx.ExecContext(ctx, "UPDATE items SET missing_since=NULL WHERE id=?", itemID); err != nil {
						return err
					}
				}
				seenIDs[itemID] = true
				if full {
					if _, err := tx.ExecContext(ctx, "UPDATE items SET thumb_attempt='' WHERE id=?", itemID); err != nil {
						return err
					}
				}
				if old.ArtSignature != artSignature {
					if _, err := tx.ExecContext(ctx, "UPDATE items SET art_version=art_version+1 WHERE id=?", itemID); err != nil {
						return err
					}
				}
				if old.Signature != signature || full {
					if err := saveMetadata(ctx, tx, itemID, item); err != nil {
						return err
					}
				}
				for _, version := range item.Versions {
					oldFile, exists := matched[version.Path]
					entry := allEntries[version.Path]
					changed := full || !exists || oldFile.Size != version.Size || oldFile.Mtime != version.Mtime
					localSTRM := version.IsStrm && version.TargetKind == "local"
					fileID := oldFile.ID
					explicitVersion := version.VersionLabel != "" || version.PartNumber > 0
					if !exists {
						result, err := tx.ExecContext(ctx, `INSERT INTO media_files(item_id,path,size,mtime,mtime_ns,fingerprint,is_strm,target,target_kind,version_label,version_explicit,part_number,added_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, itemID, version.Path, version.Size, version.Mtime/int64(time.Second), version.Mtime, entry.Fingerprint, version.IsStrm, optionalString(version.Target), optionalString(version.TargetKind), optionalString(version.VersionLabel), explicitVersion, optionalNumber(version.PartNumber), addedAt)
						if err != nil {
							return err
						}
						fileID, err = result.LastInsertId()
						if err != nil {
							return err
						}
					} else if changed || oldFile.ItemID != itemID || oldFile.Path != version.Path || old.Signature != signature {
						if _, err := tx.ExecContext(ctx, `UPDATE media_files SET item_id=?,path=?,size=?,mtime=?,mtime_ns=?,fingerprint=?,is_strm=?,target=?,target_kind=?,version_label=?,version_explicit=?,part_number=? WHERE id=?`, itemID, version.Path, version.Size, version.Mtime/int64(time.Second), version.Mtime, entry.Fingerprint, version.IsStrm, optionalString(version.Target), optionalString(version.TargetKind), optionalString(version.VersionLabel), explicitVersion, optionalNumber(version.PartNumber), fileID); err != nil {
							return err
						}
					}
					// Local STRM availability depends on its target file, verified in probeFiles.
					// Preserve missing_since here so offline targets keep their original 30-day countdown.
					if exists && oldFile.Missing && !localSTRM {
						if _, err := tx.ExecContext(ctx, "UPDATE media_files SET missing_since=NULL WHERE id=?", fileID); err != nil {
							return err
						}
					}
					seenFiles[fileID] = true
					if changed {
						if _, err := tx.ExecContext(ctx, resetProbeSQL, fileID); err != nil {
							return err
						}
					}
					if changed || old.Signature != signature {
						if err := saveSubtitles(ctx, tx, fileID, version.Subtitles); err != nil {
							return err
						}
					}
				}
			}
			return tx.Commit()
		}()
		if writeErr != nil {
			return report, writeErr
		}
	}
	if full && kind != "video" {
		// 读到的条目已经按本地文件重写：清掉插件此前为它们提供的资料、图片和询问记录。
		if err = e.resetPluginData(ctx, id, seenIDs); err != nil {
			return report, err
		}
	}
	// Files absent from accessible roots disappear immediately. Retain records
	// for the later weekly maintenance task and restoration within thirty days.
	for _, old := range oldFiles {
		if err = e.waitForSpace(ctx, id); err != nil {
			return report, err
		}
		if usedFiles[old.ID] || present[old.Path] || insideAny(protected, old.Path) {
			continue
		}
		result, markErr := e.database.Write.ExecContext(ctx, "UPDATE media_files SET missing_since=? WHERE id=? AND missing_since IS NULL", now, old.ID)
		if markErr != nil {
			return report, markErr
		}
		n, _ := result.RowsAffected()
		report.Removed += int(n)
	}
	for _, old := range oldItems {
		if err = e.waitForSpace(ctx, id); err != nil {
			return report, err
		}
		if seenIDs[old.ID] || insideAny(protected, old.Path) {
			continue
		}
		if _, err = e.database.Write.ExecContext(ctx, "UPDATE items SET missing_since=? WHERE id=? AND missing_since IS NULL AND NOT EXISTS(SELECT 1 FROM media_files WHERE item_id=? AND missing_since IS NULL)", now, old.ID, old.ID); err != nil {
			return report, err
		}
	}
	for root, inv := range inventories {
		if err = e.persistInventory(ctx, id, root, inv, previousInventory[root]); err != nil {
			return report, err
		}
	}
	// 条目已经写进数据库：先通知一次，搜索不必等到逐个文件探测完才看得到新内容。
	if e.options.Changed != nil {
		e.options.Changed(id)
	}
	if err = e.probeFiles(ctx, id, seenFiles, protected, &report); err != nil {
		return report, err
	}
	if err = e.refreshVersions(ctx, id, items, desired); err != nil {
		return report, err
	}
	// 扫描重写过的条目：把插件此前补上的资料填回空缺（见 enrich.go）。
	if err = e.reapplyPluginMeta(ctx, id, now); err != nil {
		return report, err
	}
	if err = e.thumbnails(ctx, id, &report); err != nil {
		return report, err
	}
	if err = e.refreshCounts(ctx, id); err != nil {
		return report, err
	}
	// 刮削在扫描状态回到空闲之前排好队：后台看到"扫描结束"时，已经能看到"等待刮削资料"。
	// 完全重新读取时，读到的条目此前的插件资料与询问记录已经清空（resetPluginData），
	// 这里排入的是"对全部条目重新询问"。
	e.queueEnrich(ctx, enrichJob{library: id, all: full})
	report.DurationMs = time.Since(start).Milliseconds()
	raw := jsonText(report)
	if _, err = e.database.Write.ExecContext(ctx, "UPDATE libraries SET last_scan_at=?,last_scan=?,scan_state='idle' WHERE id=?", now, raw, id); err != nil {
		return report, err
	}
	log := activity.New(e.database)
	if newCount > 0 {
		params := map[string]any{"libraryId": id, "count": newCount}
		if newCount == 1 {
			params["title"] = newTitle
		}
		if err = log.Record(ctx, "info", "item.added", params, 0); err != nil {
			return report, err
		}
	}
	if err = log.Record(ctx, "info", "scan.done", map[string]any{"libraryId": id, "added": report.Added, "updated": report.Updated, "removed": report.Removed, "durationMs": report.DurationMs, "warningCount": len(report.Warnings)}, 0); err != nil {
		return report, err
	}
	for _, warning := range report.Warnings {
		if warning.Code == "folder_unavailable" {
			_ = log.Record(ctx, "warn", "scan.folder_unavailable", map[string]any{"libraryId": id, "path": warning.Path}, 0)
		}
	}
	if e.options.Changed != nil {
		e.options.Changed(id)
	}
	e.announce(ctx, id, now, report, addedIDs)
	return report, nil
}
func nullableID(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}
func nullableRating(value float64) any {
	if value == 0 {
		return nil
	}
	return value
}

type scanTx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func saveMetadata(ctx context.Context, tx scanTx, id int64, item Item) error {
	if item.Type != "movie" && item.Type != "series" && item.Type != "video" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM item_genres WHERE item_id=?", id); err != nil {
		return err
	}
	// 类型按来源里的先后顺序保存：排在第一个的是主要类型，卡片上只显示它。
	genres := append(append([]string{}, item.Genres...), item.Metadata.Genres...)
	if err := insertGenres(ctx, tx, id, genres); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM credits WHERE item_id=?", id); err != nil {
		return err
	}
	for _, credit := range item.Metadata.Credits {
		if _, err := tx.ExecContext(ctx, "INSERT INTO people(name,image) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET image=coalesce(excluded.image,people.image)", credit.Name, optionalString(credit.Image)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO credits(item_id,person_id,kind,role,position) SELECT ?,id,?,?,? FROM people WHERE name=?", id, credit.Kind, optionalString(credit.Role), credit.Position, credit.Name); err != nil {
			return err
		}
	}
	return nil
}
func saveSubtitles(ctx context.Context, tx scanTx, id int64, subtitles []Subtitle) error {
	keep := map[string]bool{}
	for _, sub := range subtitles {
		keep[sub.Path] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO subtitles(media_file_id,path,format,language,title,is_default,is_forced,is_sdh) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(media_file_id,path) DO UPDATE SET format=excluded.format,language=excluded.language,title=excluded.title,is_default=excluded.is_default,is_forced=excluded.is_forced,is_sdh=excluded.is_sdh`, id, sub.Path, sub.Format, optionalString(sub.Language), optionalString(sub.Title), sub.IsDefault, sub.IsForced, sub.IsSDH); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,path FROM subtitles WHERE media_file_id=? AND source='local'", id)
	if err != nil {
		return err
	}
	remove := []int64{}
	for rows.Next() {
		var sid int64
		var path string
		if err = rows.Scan(&sid, &path); err != nil {
			break
		}
		if !keep[path] {
			remove = append(remove, sid)
		}
	}
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, sid := range remove {
		if _, err = tx.ExecContext(ctx, "DELETE FROM subtitles WHERE id=?", sid); err != nil {
			return err
		}
	}
	return nil
}
func (e *Engine) refreshCounts(ctx context.Context, id int64) error {
	_, err := e.database.Write.ExecContext(ctx, `UPDATE items SET child_count=(SELECT count(*) FROM items child WHERE child.type='episode' AND child.missing_since IS NULL AND ((items.type='series' AND child.series_id=items.id) OR (items.type='season' AND child.parent_id=items.id))),season_count=(SELECT count(*) FROM items child WHERE child.type='season' AND child.parent_id=items.id AND child.missing_since IS NULL AND coalesce(child.season_number,0)>0 AND EXISTS(SELECT 1 FROM items ep WHERE ep.type='episode' AND ep.parent_id=child.id AND ep.missing_since IS NULL)),added_at=coalesce((SELECT max(child.added_at) FROM items child WHERE child.type='episode' AND child.series_id=items.id AND child.missing_since IS NULL),added_at),is_uhd=EXISTS(SELECT 1 FROM items child WHERE child.type='episode' AND child.missing_since IS NULL AND child.is_uhd=1 AND ((items.type='series' AND child.series_id=items.id) OR (items.type='season' AND child.parent_id=items.id))) WHERE library_id=? AND type IN ('series','season')`, id)
	return err
}
